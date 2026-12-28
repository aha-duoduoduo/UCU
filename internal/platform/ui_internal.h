// Shared between the menu bar item (status.m), its panel (popover.m) and the window.
#ifndef UCU_UI_INTERNAL_H
#define UCU_UI_INTERNAL_H

#import <AppKit/AppKit.h>

@class UCUState;

UCUState *ucu_status_state(void);                     // status.m: the latest state Go pushed
void ucu_status_send(NSString *action, NSString *arg); // status.m: a choice back to Go (ui_state.h names them)
void ucu_status_highlight(BOOL on);                     // status.m: the item looks pressed while its panel is open
// status.m: a website typed in the window, read by Go at once: the entry for it, or the
// one already listed (listed set), or "" when it cannot be added.
NSString *ucu_site_input(NSString *text, BOOL *listed);
void ucu_main_window_refresh(void);                   // window.m: redraw with the latest state
void ucu_main_window_show_now(BOOL autoRequest);      // window.m: on the main thread
void ucu_popover_toggle(NSStatusBarButton *button);   // popover.m: the menu bar item's panel
void ucu_popover_refresh(void);
NSImage *ucu_harness_icon(NSString *harness, CGFloat size); // harness_icon.m: "claude", "codex", "antigravity", "pi"; a template image
CGPathRef ucu_harness_path(NSString *harness); // its outline, y down, kept by the callee; NULL for Pi. Also "codex cursor"
enum { kUCUPiDots = 10 };
NSView *ucu_cover_view(NSSize size); // cover_art.m: what the cover shows
void ucu_cover_view_show(NSView *view, NSDictionary *picture, CGFloat scale); // as cover_layout.go lays it out
CGPathRef ucu_pi_dot(CGRect rect, int i); // the caller releases it

// permissions.m: what the window lists, each a dictionary with key, title, detail, symbol
// and the System Settings pane.
NSArray<NSDictionary *> *ucu_permissions(void);
BOOL ucu_permission_granted(NSString *key);
void ucu_permission_request(NSDictionary *perm);

// permission_guide.m: floating step-by-step guide docked beneath System Settings.
BOOL ucu_permission_asked(NSString *key); // whether the system was ever asked for it
void ucu_permission_guide_show(BOOL ask); // ask: request the first missing one too, if never asked

#endif
