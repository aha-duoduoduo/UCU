// The cover: black windows over every display while the user is away and agents go on
// working. It hides the screen from eyes only: UCU's captures leave its own windows out
// (desktop.m), the pointer goes through, and nothing takes the keyboard. Input that is not
// UCU's own is kept from the apps below and reported, and the computer stays awake.
#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <IOKit/pwr_mgt/IOPMLib.h>
#include <stdatomic.h>
#import "bridge.h"
#import "ui_internal.h"
#import "skylight.h"
#import "util.h"
#include "_cgo_export.h"

// A cover the window server takes for solid makes it call every window below hidden, and
// apps stop drawing: agents would see old pictures. At this opacity they stay visible to it
// (macOS 27.3, 2026-12-28), and what comes through is less than one step of brightness.
static const CGFloat kCoverAlpha = 0.9999;

static NSMutableArray<NSPanel *> *gCovers; // main thread
static IOPMAssertionID gDisplayAwake, gSystemAwake;

// The input watch, on its own thread. Times are of CLOCK_UPTIME_RAW, in nanoseconds.
static _Atomic uint64_t gLastInput;
static _Atomic int gEscape, gGuarding, gBroken;
static _Atomic uint32_t gKeysSeen;
static CFMachPortRef gInputTap;
static CFRunLoopRef gInputLoop;

// Secure input hides even our own keystrokes from the tap. macOS still counts
// them (2026-12-31), so count our key downs at the sender only.
void ucu_cover_key_posted(void) { gKeysSeen++; }

static void ucu_cover_broken(const char *why) {
    if (!atomic_exchange(&gBroken, 1)) ucuCoverBroken((char *)why);
}

static void ucu_cover_input(const char *why) {
    gLastInput = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
    if (gGuarding) ucu_cover_broken(why);
}

// A mouse also reports movement that moves nothing (one in four, 2026-12-28).
static BOOL ucu_cover_still(CGEventRef e) {
    if (CGEventGetIntegerValueField(e, kCGMouseEventDeltaX) || CGEventGetIntegerValueField(e, kCGMouseEventDeltaY)) return NO;
    CGEventRef now = CGEventCreate(NULL);
    BOOL still = now && CGPointEqualToPoint(CGEventGetLocation(now), CGEventGetLocation(e));
    if (now) CFRelease(now);
    return still;
}

// At the HID end, before any other program's tap: what a mouse or keyboard utility swallows
// and sends again itself is seen both times. Whatever UCU did not send counts as the
// user's; a Logitech wheel arrives as sent by Logi Options+ (2026-12-28).
static CGEventRef ucu_cover_tap(CGEventTapProxy proxy, CGEventType type, CGEventRef e, void *info) {
    if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
        if (gInputTap) CGEventTapEnable(gInputTap, true);
        ucu_cover_input("the input watch was interrupted");
        return e;
    }
    if (CGEventGetIntegerValueField(e, kCGEventSourceUserData) == kUCUForegroundEventTag) return e;
    if (type == kCGEventKeyDown && !CGEventGetIntegerValueField(e, kCGKeyboardEventAutorepeat)) gKeysSeen++; // as the system counts them
    if (type == kCGEventNull) return e;
    if (type == kCGEventMouseMoved && ucu_cover_still(e)) return e;
    if (type == kCGEventKeyDown && CGEventGetIntegerValueField(e, kCGKeyboardEventKeycode) == kVK_Escape) gEscape = 1;
    ucu_cover_input("keyboard or mouse input");
    switch (type) { // releases go on: what was held when the cover went up must not stay held
    case kCGEventLeftMouseUp: case kCGEventRightMouseUp: case kCGEventOtherMouseUp:
    case kCGEventKeyUp: case kCGEventFlagsChanged: return e;
    default: return NULL;
    }
}

// Keys typed while an app holds secure input (a password field) reach no tap, but the
// system counts them.
static uint32_t gKeysBefore; // the system's count when the watch began, on its thread
static int gKeysBehind;
static uint32_t ucu_cover_keys(void) { return CGEventSourceCounterForEventType(kCGEventSourceStateHIDSystemState, kCGEventKeyDown); }
static void ucu_cover_count(CFRunLoopTimerRef timer, void *info) {
    if (ucu_cover_keys() - gKeysBefore <= gKeysSeen) { gKeysBehind = 0; return; }
    if (++gKeysBehind < 2) return; // the tap may be a moment later than the count
    gKeysBefore = ucu_cover_keys() - gKeysSeen;
    gKeysBehind = 0;
    ucu_cover_input("a key typed into a password field");
}

static BOOL ucu_cover_watch(void) {
    CFMachPortRef tap = CGEventTapCreate(kCGHIDEventTap, kCGHeadInsertEventTap, kCGEventTapOptionDefault,
                                         kCGEventMaskForAllEvents, ucu_cover_tap, NULL);
    if (!tap) return NO;
    gInputTap = tap;
    dispatch_semaphore_t ready = dispatch_semaphore_create(0);
    [NSThread detachNewThreadWithBlock:^{
        gKeysSeen = 0;
        gKeysBehind = 0;
        gKeysBefore = ucu_cover_keys();
        CFRunLoopSourceRef source = CFMachPortCreateRunLoopSource(NULL, tap, 0);
        CFRunLoopTimerRef timer = CFRunLoopTimerCreate(NULL, CFAbsoluteTimeGetCurrent(), 0.25, 0, 0, ucu_cover_count, NULL);
        CFRunLoopAddSource(CFRunLoopGetCurrent(), source, kCFRunLoopDefaultMode);
        CFRunLoopAddTimer(CFRunLoopGetCurrent(), timer, kCFRunLoopDefaultMode);
        gInputLoop = (CFRunLoopRef)CFRetain(CFRunLoopGetCurrent());
        dispatch_semaphore_signal(ready);
        CFRunLoopRun(); // until ucu_cover_hide stops it
        CFRunLoopTimerInvalidate(timer);
        CFRelease(timer);
        CFRelease(source);
        CFRelease(tap);
    }];
    dispatch_semaphore_wait(ready, DISPATCH_TIME_FOREVER);
    return YES;
}

static void ucu_cover_displays(CGDirectDisplayID display, CGDisplayChangeSummaryFlags flags, void *info) {
    if (!(flags & kCGDisplayBeginConfigurationFlag)) ucu_cover_broken("the displays changed"); // before the guard too: a new one has no cover
}

// The pointer belongs to the app in front; UCU, never in front, may hide it only once its
// connection says so.
static void ucu_cover_pointer(BOOL hide) {
    typedef int32_t (*SetFn)(uint32_t cid, uint32_t target, CFStringRef key, CFTypeRef value);
    typedef uint32_t (*ConnectionFn)(void);
    SetFn set = (SetFn)ucu_resolve(kUCUSkyLight, "SLSSetConnectionProperty");
    ConnectionFn connection = (ConnectionFn)ucu_resolve(kUCUSkyLight, "SLSMainConnectionID");
    if (hide && set && connection) set(connection(), connection(), CFSTR("SetsCursorInBackground"), kCFBooleanTrue);
    if (hide) CGDisplayHideCursor(kCGNullDirectDisplay);
    else CGDisplayShowCursor(kCGNullDirectDisplay);
}

static NSPanel *ucu_cover_panel(NSScreen *screen) {
    NSPanel *w = [[NSPanel alloc] initWithContentRect:screen.frame
                                            styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                              backing:NSBackingStoreBuffered defer:NO];
    w.releasedWhenClosed = NO;
    w.hidesOnDeactivate = NO;
    w.hasShadow = NO;
    w.ignoresMouseEvents = YES;
    w.animationBehavior = NSWindowAnimationBehaviorNone;
    w.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorStationary |
                           NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorIgnoresCycle;
    w.level = CGShieldingWindowLevel();
    w.opaque = NO;
    w.backgroundColor = NSColor.blackColor;
    w.alphaValue = kCoverAlpha;
    w.contentView = ucu_cover_view(screen.frame.size);
    [w setFrame:screen.frame display:NO];
    return w;
}

static void ucu_cover_awake(BOOL on) {
    IOPMAssertionID *held[] = {&gDisplayAwake, &gSystemAwake};
    CFStringRef types[] = {kIOPMAssertPreventUserIdleDisplaySleep, kIOPMAssertPreventUserIdleSystemSleep};
    for (int i = 0; i < 2; i++) {
        if (on && !*held[i]) IOPMAssertionCreateWithName(types[i], kIOPMAssertionLevelOn, CFSTR("UCU: agents work behind the cover"), held[i]);
        else if (!on && *held[i]) { IOPMAssertionRelease(*held[i]); *held[i] = 0; }
    }
}

void ucu_cover_draw(const char *picture_json) {
    UCU_POOL;
    NSDictionary *picture = [NSJSONSerialization JSONObjectWithData:[NSData dataWithBytes:picture_json length:strlen(picture_json)] options:0 error:NULL];
    ucu_main_sync(^{
        NSPanel *first = gCovers.firstObject; // on the main display, as NSScreen lists it first
        if (first) ucu_cover_view_show(first.contentView, picture, first.backingScaleFactor);
    });
}

// The lock of the Apple menu and ⌃⌘Q. There is no public call for it.
static int (*ucu_cover_lock(void))(void) {
    return ucu_resolve("/System/Library/PrivateFrameworks/login.framework/login", "SACLockScreenImmediate");
}

int ucu_cover_show(int guarding, char **err) {
    UCU_POOL;
    if (!ucu_cover_lock()) { ucu_set_err(err, @"this macOS has no lock UCU can call"); return 0; } // the cover would never end
    gEscape = gBroken = 0;
    gGuarding = guarding; // before the watch, which keeps input from any other
    gLastInput = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
    if (!ucu_cover_watch()) { ucu_set_err(err, @"UCU may not watch the keyboard and mouse: it needs Accessibility"); return 0; }
    ucu_cover_awake(YES);
    ucu_main_sync(^{
        CGDisplayRegisterReconfigurationCallback(ucu_cover_displays, NULL); // before the displays are listed
        gCovers = [NSMutableArray array];
        for (NSScreen *s in NSScreen.screens) [gCovers addObject:ucu_cover_panel(s)];
        for (NSPanel *w in gCovers) [w orderFrontRegardless];
        ucu_cover_pointer(YES);
    });
    return 1;
}

void ucu_cover_guard(void) { gGuarding = 1; }

double ucu_cover_quiet(int *escape) {
    *escape = gEscape;
    return (double)(clock_gettime_nsec_np(CLOCK_UPTIME_RAW) - gLastInput) / NSEC_PER_SEC;
}

void ucu_cover_hide(void) {
    UCU_POOL;
    gGuarding = 0;
    if (gInputTap) {
        CFMachPortRef tap = gInputTap;
        gInputTap = NULL;
        CFMachPortInvalidate(tap);
        CFRunLoopStop(gInputLoop);
        CFRelease(gInputLoop);
        gInputLoop = NULL;
    }
    ucu_main_sync(^{
        if (!gCovers) return;
        CGDisplayRemoveReconfigurationCallback(ucu_cover_displays, NULL);
        ucu_cover_pointer(NO);
        for (NSPanel *w in gCovers) [w close];
        gCovers = nil;
    });
    ucu_cover_awake(NO);
}

int ucu_can_lock(void) { return ucu_cover_lock() != NULL; }

int ucu_lock_screen(void) {
    int (*lock)(void) = ucu_cover_lock();
    return lock && lock() == 0;
}
