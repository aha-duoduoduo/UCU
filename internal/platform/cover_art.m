// What the cover shows (laid out in cover_layout.go): the clock in dots, and the mark of each
// agent, still and dim while it rests, moving a little in its own way while it works. The
// motion is Core Animation's, which costs UCU nothing for the hours the cover may be up.
#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#import "uikit.h"
#import "ui_internal.h"

@interface UCUCoverMark : CALayer
@property(nonatomic) NSString *agent;
@property(nonatomic) NSNumber *working; // nil until first set
@property(nonatomic) CALayer *body, *asking;
@property(nonatomic) CAShapeLayer *cursor;
@end

@implementation UCUCoverMark
@end

static CAShapeLayer *ucu_mark_shape(CGPathRef path, CGRect bounds) {
    CAShapeLayer *l = [CAShapeLayer layer];
    l.frame = bounds;
    l.path = path;
    l.fillColor = NSColor.whiteColor.CGColor;
    return l;
}

// The transform that fits a mark's own coordinates into a square, centered.
static CGAffineTransform ucu_mark_fit(CGPathRef path, CGFloat side) {
    CGRect box = CGPathGetPathBoundingBox(path);
    CGFloat scale = side / MAX(box.size.width, box.size.height);
    return CGAffineTransformMake(scale, 0, 0, scale, side / 2 - CGRectGetMidX(box) * scale, side / 2 - CGRectGetMidY(box) * scale);
}

static CAShapeLayer *ucu_mark_fitted(CGPathRef path, CGAffineTransform fit, CGRect bounds) {
    CGPathRef at = CGPathCreateCopyByTransformingPath(path, &fit);
    CAShapeLayer *l = ucu_mark_shape(at, bounds);
    CGPathRelease(at);
    return l;
}

static UCUCoverMark *ucu_cover_mark(NSString *agent, CGFloat side, CGFloat scale) {
    UCUCoverMark *m = [UCUCoverMark layer];
    CGRect box = CGRectMake(0, 0, side, side);
    m.agent = agent;
    m.bounds = box;
    NSString *icon = [agent componentsSeparatedByString:@" "].firstObject; // "claude code"
    CGPathRef path = ucu_harness_path(icon);
    if (path) {
        CGAffineTransform fit = ucu_mark_fit(path, side);
        m.body = ucu_mark_fitted(path, fit, box);
        if ([icon isEqual:@"codex"]) {
            m.cursor = ucu_mark_fitted(ucu_harness_path(@"codex cursor"), fit, box);
            m.cursor.opacity = 0; // the line is a gap in the mark; this fills it, seam and all
            m.cursor.strokeColor = NSColor.whiteColor.CGColor;
            m.cursor.lineWidth = 0.6;
            [m.body addSublayer:m.cursor];
        }
    } else {
        m.body = [CALayer layer];
        m.body.frame = box;
        for (int i = 0; i < kUCUPiDots; i++) {
            CGPathRef dot = ucu_pi_dot(CGRectInset(box, side * 0.07, side * 0.07), i);
            [m.body addSublayer:ucu_mark_shape(dot, box)];
            CGPathRelease(dot);
        }
    }
    m.body.opacity = 0;
    [m addSublayer:m.body];
    CGPathRef dot = CGPathCreateWithEllipseInRect(CGRectMake(side * 0.98, -side * 0.12, side * 0.13, side * 0.13), NULL);
    m.asking = ucu_mark_shape(dot, box);
    CGPathRelease(dot);
    m.asking.opacity = 0;
    [m addSublayer:m.asking];
    for (CALayer *l in [m.body.sublayers ?: @[] arrayByAddingObjectsFromArray:@[m, m.body, m.asking]]) l.contentsScale = scale;
    return m;
}

static CAAnimation *ucu_there_and_back(NSString *key, double from, double to, double seconds) {
    CABasicAnimation *a = [CABasicAnimation animationWithKeyPath:key];
    a.fromValue = @(from);
    a.toValue = @(to);
    a.duration = seconds / 2;
    a.autoreverses = YES;
    a.repeatCount = HUGE_VALF;
    a.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseInEaseOut];
    return a;
}

static void ucu_mark_move(UCUCoverMark *m) {
    CGFloat side = m.bounds.size.width;
    if ([m.agent isEqual:@"claude code"]) { // the spark turns slowly
        CABasicAnimation *turn = [CABasicAnimation animationWithKeyPath:@"transform.rotation.z"];
        turn.byValue = @(2 * M_PI);
        turn.duration = 36;
        turn.repeatCount = HUGE_VALF;
        [m.body addAnimation:turn forKey:@"turn"];
        [m.body addAnimation:ucu_there_and_back(@"transform.scale", 0.96, 1.02, 3) forKey:@"breathe"];
    } else if (m.cursor) { // its cursor blinks
        CAKeyframeAnimation *blink = [CAKeyframeAnimation animationWithKeyPath:@"opacity"];
        blink.values = @[@0, @0, @1, @1, @0];
        blink.keyTimes = @[@0, @0.42, @0.5, @0.92, @1];
        blink.duration = 1.5;
        blink.repeatCount = HUGE_VALF;
        [m.cursor addAnimation:blink forKey:@"blink"];
    } else if ([m.agent isEqual:@"antigravity"]) { // it floats
        [m.body addAnimation:ucu_there_and_back(@"transform.translation.y", 0, -side * 0.05, 3) forKey:@"float"];
    } else { // its dots light up one after another
        [m.body.sublayers enumerateObjectsUsingBlock:^(CALayer *dot, NSUInteger i, BOOL *stop) {
            CAKeyframeAnimation *run = [CAKeyframeAnimation animationWithKeyPath:@"opacity"];
            run.values = @[@1, @0.55, @0.55, @1];
            run.keyTimes = @[@0, @0.5, @0.96, @1];
            run.duration = 3;
            run.timeOffset = 3 - 3.0 * i / kUCUPiDots;
            run.repeatCount = HUGE_VALF;
            [dot addAnimation:run forKey:@"run"];
        }];
    }
}

static void ucu_mark_rest(UCUCoverMark *m) {
    CALayer *now = m.body.presentationLayer;
    if (now) m.body.transform = now.transform; // it stops where it is
    [m.body removeAllAnimations];
    for (CALayer *l in m.body.sublayers) [l removeAllAnimations];
}

@interface UCUCoverView : UCUFlippedView
@property(nonatomic) NSMutableDictionary<NSNumber *, CAShapeLayer *> *dots; // by brightness
@property(nonatomic) NSMutableDictionary<NSString *, UCUCoverMark *> *marks;
@end

@implementation UCUCoverView
@end

NSView *ucu_cover_view(NSSize size) {
    UCUCoverView *v = [[UCUCoverView alloc] initWithFrame:NSMakeRect(0, 0, size.width, size.height)];
    v.wantsLayer = YES;
    v.dots = [NSMutableDictionary dictionary];
    v.marks = [NSMutableDictionary dictionary];
    return v;
}

void ucu_cover_view_show(NSView *view, NSDictionary *picture, CGFloat scale) {
    UCUCoverView *v = (UCUCoverView *)view;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    NSMutableDictionary<NSNumber *, id> *paths = [NSMutableDictionary dictionary];
    for (NSDictionary *d in picture[@"dots"]) {
        if (!paths[d[@"a"]]) paths[d[@"a"]] = CFBridgingRelease(CGPathCreateMutable());
        CGPathAddRect((__bridge CGMutablePathRef)paths[d[@"a"]], NULL, CGRectMake([d[@"x"] doubleValue], [d[@"y"] doubleValue], [d[@"s"] doubleValue], [d[@"s"] doubleValue]));
    }
    for (NSNumber *a in paths) {
        if (!v.dots[a]) {
            v.dots[a] = ucu_mark_shape(NULL, v.bounds);
            v.dots[a].opacity = a.floatValue;
            v.dots[a].contentsScale = scale;
            [v.layer addSublayer:v.dots[a]];
        }
        v.dots[a].path = (__bridge CGPathRef)paths[a];
    }
    NSMutableSet *gone = [NSMutableSet setWithArray:v.marks.allKeys];
    for (NSDictionary *d in picture[@"marks"]) {
        NSString *agent = d[@"name"];
        [gone removeObject:agent];
        UCUCoverMark *m = v.marks[agent];
        if (!m) {
            v.marks[agent] = m = ucu_cover_mark(agent, [d[@"s"] doubleValue], scale);
            [v.layer addSublayer:m];
        }
        m.position = CGPointMake([d[@"x"] doubleValue], [d[@"y"] doubleValue]);
    }
    for (NSString *agent in gone) {
        [v.marks[agent] removeFromSuperlayer];
        [v.marks removeObjectForKey:agent];
    }
    [CATransaction commit];
    [CATransaction begin];
    [CATransaction setAnimationDuration:0.6];
    for (NSDictionary *d in picture[@"marks"]) {
        UCUCoverMark *m = v.marks[d[@"name"]];
        BOOL working = [d[@"working"] boolValue];
        if (!m.working || m.working.boolValue != working) {
            m.working = @(working);
            if (working) ucu_mark_move(m); else ucu_mark_rest(m);
            m.body.opacity = working ? 1 : 0.3;
        }
        m.asking.opacity = [d[@"asking"] boolValue] ? 1 : 0;
    }
    [CATransaction commit];
}
