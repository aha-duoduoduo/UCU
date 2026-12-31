// Which windows are in front of which, and a window put before the others of its app.
#import <AppKit/AppKit.h>
#import "ax_internal.h"
#import "bridge.h"
#import "overlay_internal.h"
#import "skylight.h"
#import "util.h"

// The desktops of every display; current: those that show now.
static NSArray<NSNumber *> *ucu_desktops(int cid, BOOL current) {
    static CFArrayRef (*displays)(int cid);
    static dispatch_once_t once;
    dispatch_once(&once, ^{ displays = ucu_resolve(kUCUSkyLight, "SLSCopyManagedDisplaySpaces"); });
    if (!displays) return nil;
    NSMutableArray *out = [NSMutableArray array];
    for (NSDictionary *d in (NSArray *)CFBridgingRelease(displays(cid)))
        for (NSDictionary *s in current ? @[d[@"Current Space"] ?: @{}] : d[@"Spaces"])
            if (s[@"id64"]) [out addObject:s[@"id64"]];
    return out;
}

// The windows shown on desktops (every one for nil), front to back, without minimized ones.
// CGWindowListCopyWindowInfo tells the order of on-screen windows only: its list of all
// windows is in none (CGWindow.h promises none; measured on macOS 27.3.1, 2026-12-28), and
// does not change as windows are raised. The call and its option 2 are yabai's (MIT); its order
// was that of the on-screen list and took 0.1 ms.
static NSArray<NSNumber *> *ucu_front_to_back(NSArray<NSNumber *> *desktops) {
    static int (*connection)(void);
    static CFArrayRef (*copy)(int cid, uint32_t owner, CFArrayRef spaces, uint32_t options, uint64_t *set, uint64_t *clear);
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        connection = ucu_resolve(kUCUSkyLight, "SLSMainConnectionID");
        copy = ucu_resolve(kUCUSkyLight, "SLSCopyWindowsWithOptionsAndTags");
    });
    if (connection && copy) {
        uint64_t set = 0, clear = 0;
        if (!desktops) desktops = ucu_desktops(connection(), NO);
        CFArrayRef ids = desktops.count ? copy(connection(), 0, (__bridge CFArrayRef)desktops, 2, &set, &clear) : NULL;
        if (ids) return CFBridgingRelease(ids);
    }
    NSMutableArray *out = [NSMutableArray array];
    for (NSDictionary *w in (NSArray *)CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID)))
        [out addObject:w[(id)kCGWindowNumber]];
    return out;
}

NSArray<NSNumber *> *ucu_windows_front_to_back(void) { return ucu_front_to_back(nil); }

// The app's documents and dialogs before this one on the desktops that show now, or on its own
// desktop when that does not show. A sheet attached to it does not count. -1 when
// the window is on no desktop: minimized, or its app is hidden.
int ucu_windows_before(int pid, uint32_t wid, uint32_t *before, int max) {
    UCU_POOL;
    int (*connection)(void) = ucu_resolve(kUCUSkyLight, "SLSMainConnectionID");
    NSArray *own = ucu_window_spaces(wid), *showing = connection ? ucu_desktops(connection(), YES) : nil;
    BOOL shows = !own.count || [own firstObjectCommonWithArray:showing ?: @[]];
    NSArray *ids = ucu_front_to_back(shows ? showing : own);
    NSUInteger at = [ids indexOfObject:@(wid)];
    if (at == NSNotFound) return -1;
    int n = 0;
    for (NSNumber *other in [ids subarrayWithRange:NSMakeRange(0, at)]) {
        uint32_t one = other.unsignedIntValue;
        NSDictionary *info = ucu_window_info(one);
        if ([info[(id)kCGWindowOwnerPID] intValue] != pid || !ucu_normal_window(one)) continue;
        uint32_t holder = one;
        while (holder && holder != wid) holder = ucu_parent_window(holder);
        if (!holder && n < max) before[n++] = one;
    }
    return n;
}
