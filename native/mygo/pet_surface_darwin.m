//go:build darwin

#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#import <CoreGraphics/CoreGraphics.h>
#import <ColorSync/ColorSync.h>
#import <IOSurface/IOSurface.h>

extern void YYPetInput(uintptr_t handle, char *op);

static void emitPet(NSWindow *panel, char *op) {
    YYPetInput((uintptr_t)(__bridge void *)panel, op);
}

extern void YYPetPointerAt(uintptr_t handle, int x, int y);
extern void YYPetInputAt(uintptr_t handle, char *op, int x, int y);

// A busy run loop may deliver a press after the pointer has moved. Keep
// both drag endpoints in screen coordinates from the original events.
static void emitPetAt(NSWindow *panel, NSEvent *event, char *op) {
    NSPoint point = event ? [panel convertPointToScreen:event.locationInWindow]
                          : NSMakePoint(NSMidX(panel.frame), NSMidY(panel.frame));
    YYPetInputAt((uintptr_t)(__bridge void *)panel, op, (int)lround(point.x),
                 (int)lround(NSMaxY(NSScreen.screens.firstObject.frame) - point.y));
}

@interface YYPetPanel : NSPanel
@end

@implementation YYPetPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }
- (void)resignKeyWindow {
    [super resignKeyWindow];
    emitPet(self, "blur");
}
- (void)displayChanged:(NSNotification *)note { emitPet(self, "display"); }
- (void)performClose:(id)sender { emitPet(self, "hide"); }
@end

@interface YYPetView : NSView
@property(nonatomic, strong) NSTimer *pointerTimer;
@property(nonatomic, strong) IOSurface *spare;
@property(nonatomic) NSPoint lastPoint;
@property(nonatomic) BOOL near;
- (void)samplePointer;
- (void)stopPointer;

@end

@implementation YYPetView
- (BOOL)isOpaque { return NO; }
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (void)stopPointer {
    [self.pointerTimer invalidate];
    self.pointerTimer = nil;
    self.lastPoint = NSMakePoint(-2, -2);
}

// The transparent panel can be click-through, so tracking areas alone cannot
// reliably report re-entry. Sample locally without a global mouse monitor.
- (void)samplePointer {
    NSWindow *panel = self.window;
    if (!panel) return;
    NSPoint point = panel.mouseLocationOutsideOfEventStream;
    BOOL near = NSPointInRect(point, NSInsetRect(self.bounds, -160, -160));
    if (!self.pointerTimer || near != self.near) {
        [self.pointerTimer invalidate];
        self.near = near;
        __weak YYPetView *view = self;
        self.pointerTimer = [NSTimer timerWithTimeInterval:near ? 0.032 : 0.10 repeats:YES
            block:^(NSTimer *timer) { [view samplePointer]; }];
        self.pointerTimer.tolerance = near ? 0.005 : 0.015;
        [NSRunLoop.mainRunLoop addTimer:self.pointerTimer forMode:NSRunLoopCommonModes];
    }
    point = NSMakePoint(round(point.x), round(NSHeight(self.bounds) - point.y));
    if (!NSPointInRect(point, self.bounds)) point = NSMakePoint(-1, -1);
    if (NSEqualPoints(point, self.lastPoint)) return;
    self.lastPoint = point;
    YYPetPointerAt((uintptr_t)(__bridge void *)panel, (int)point.x, (int)point.y);
}
- (void)mouseDown:(NSEvent *)event {
    if (event.modifierFlags & NSEventModifierFlagControl) {
        emitPetAt(self.window, event, "petMenu");
        return;
    }
    [self.window makeFirstResponder:self];
    if (event.clickCount >= 2) emitPet(self.window, "showMain");
    else emitPetAt(self.window, event, "startDrag");
}
- (void)mouseDragged:(NSEvent *)event {} // The shared player samples only during a drag.
- (void)mouseUp:(NSEvent *)event { emitPetAt(self.window, event, "stopDrag"); }
- (void)rightMouseDown:(NSEvent *)event { emitPetAt(self.window, event, "petMenu"); }
- (void)rightMouseUp:(NSEvent *)event {}
- (void)keyDown:(NSEvent *)event {
    if (event.isARepeat) return;
    switch (event.keyCode) {
        case 36: case 49: case 76:
            emitPet(self.window, "focus");
            emitPet(self.window, "wave");
            break;
        case 48: emitPet(self.window, "focus"); break;
        case 53:
            emitPet(self.window, "cancel");
            emitPet(self.window, "blur");
            break;
        default: [super keyDown:event];
    }
}
- (BOOL)isAccessibilityElement { return YES; }
- (NSAccessibilityRole)accessibilityRole { return NSAccessibilityButtonRole; }
- (NSString *)accessibilityLabel { return @"YouYu 桌宠"; }
- (BOOL)accessibilityPerformShowMenu {
    emitPetAt(self.window, nil, "petMenu");
    return YES;
}
- (BOOL)accessibilityPerformPress {
    emitPet(self.window, "wave");
    return YES;
}
@end

static YYPetPanel *petPanel(uintptr_t handle) {
    return (__bridge YYPetPanel *)(void *)handle;
}

// AppKit uses points with an upward y-axis. MyGo uses the primary screen's top left.
static NSRect petFrame(int x, int y, int width, int height) {
    return NSMakeRect(x, NSMaxY(NSScreen.screens.firstObject.frame) - y - height, width, height);
}

uintptr_t YYPetOpen(int x, int y, int width, int height) {
    @autoreleasepool {
        YYPetPanel *panel = [[YYPetPanel alloc] initWithContentRect:petFrame(x, y, width, height)
            styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
        if (!panel) return 0;
        panel.releasedWhenClosed = NO;
        panel.hidesOnDeactivate = NO;
        panel.opaque = NO;
        panel.hasShadow = NO;
        panel.backgroundColor = NSColor.clearColor;
        panel.floatingPanel = YES;
        panel.level = NSFloatingWindowLevel;
        panel.ignoresMouseEvents = YES;
        panel.collectionBehavior = NSWindowCollectionBehaviorFullScreenNone;
        panel.title = @"YouYu 桌宠";
        YYPetView *view = [[YYPetView alloc] initWithFrame:NSMakeRect(0, 0, width, height)];
        view.layer = [CALayer layer];
        view.wantsLayer = YES;
        view.lastPoint = NSMakePoint(-2, -2);
        panel.contentView = view;
        [panel makeFirstResponder:view];
        [NSWorkspace.sharedWorkspace.notificationCenter addObserver:panel selector:@selector(displayChanged:)
            name:NSWorkspaceAccessibilityDisplayOptionsDidChangeNotification object:nil];
        [NSNotificationCenter.defaultCenter addObserver:panel selector:@selector(displayChanged:)
            name:NSWindowDidChangeBackingPropertiesNotification object:panel];
        return (uintptr_t)(__bridge_retained void *)panel;
    }
}

void YYPetClose(uintptr_t handle) {
    @autoreleasepool {
        YYPetPanel *panel = (__bridge_transfer YYPetPanel *)(void *)handle;
        [NSWorkspace.sharedWorkspace.notificationCenter removeObserver:panel];
        [NSNotificationCenter.defaultCenter removeObserver:panel];
        [(YYPetView *)panel.contentView stopPointer];
        [panel close];
    }
}

void YYPetShow(uintptr_t handle, int visible) {
    @autoreleasepool {
        YYPetPanel *panel = petPanel(handle);
        YYPetView *view = (YYPetView *)panel.contentView;
        if (visible) {
            [panel orderFrontRegardless];
            [view samplePointer];
        } else {
            [view stopPointer];
            [panel orderOut:nil];
        }
    }
}

void YYPetMove(uintptr_t handle, int x, int y, int width, int height) {
    @autoreleasepool {
        [petPanel(handle) setFrame:petFrame(x, y, width, height) display:NO];
    }
}

void YYPetIgnore(uintptr_t handle, int ignore) {
    petPanel(handle).ignoresMouseEvents = ignore != 0;
}

double YYPetDoubleClickInterval(void) { return NSEvent.doubleClickInterval; }

int YYPetReduceMotion(void) {
    return NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
}

static IOSurface *petBuffer(YYPetView *view, int width, int height) {
    IOSurface *buffer = view.spare;
    if (buffer.width != width || buffer.height != height || buffer.inUse) {
        buffer = [[IOSurface alloc] initWithProperties:@{
            IOSurfacePropertyKeyWidth: @(width), IOSurfacePropertyKeyHeight: @(height),
            IOSurfacePropertyKeyBytesPerElement: @4, IOSurfacePropertyKeyPixelFormat: @((OSType)'BGRA')
        }];
        if (!buffer) return nil;
        CGColorSpaceRef colors = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        [buffer setAttachment:CFBridgingRelease(CGColorSpaceCopyPropertyList(colors))
                       forKey:(__bridge NSString *)kIOSurfaceColorSpace];
        CGColorSpaceRelease(colors);
    }
    return buffer;
}

static id petStill(const void *rgba, int width, int height) {
    NSData *data = [[NSData alloc] initWithBytes:rgba length:(NSUInteger)width * height * 4];
    CGDataProviderRef provider = CGDataProviderCreateWithCFData((__bridge CFDataRef)data);
    if (!provider) return nil;
    CGColorSpaceRef colors = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGImageRef image = CGImageCreate(width, height, 8, 32, width * 4, colors,
        kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big,
        provider, NULL, false, kCGRenderingIntentDefault);
    CGColorSpaceRelease(colors);
    CGDataProviderRelease(provider);
    return CFBridgingRelease(image);
}

static IOSurface *petAnimationFrame(YYPetView *view, const uint8_t *rgba, int width, int height) {
    IOSurface *buffer = petBuffer(view, width, height);
    if (!buffer || [buffer lockWithOptions:0 seed:NULL] != KERN_SUCCESS) return nil;
    size_t stride = buffer.bytesPerRow;
    uint8_t *base = buffer.baseAddress;
    for (int y = 0; y < height; y++) {
        uint8_t *dst = base + y * stride;
        const uint8_t *src = rgba + y * width * 4;
        for (int i = 0; i < width * 4; i += 4) {
            dst[i] = src[i + 2];
            dst[i + 1] = src[i + 1];
            dst[i + 2] = src[i];
            dst[i + 3] = src[i + 3];
        }
    }
    return [buffer unlockWithOptions:0 seed:NULL] == KERN_SUCCESS ? buffer : nil;
}

int YYPetPresent(uintptr_t handle, const void *rgba, int width, int height, int animated) {
    @autoreleasepool {
        YYPetView *view = (YYPetView *)petPanel(handle).contentView;
        // The first frame and still poses need no streaming buffers.
        id previous = view.layer.contents;
        IOSurface *next = animated && previous ? petAnimationFrame(view, rgba, width, height) : nil;
        id contents = next ?: petStill(rgba, width, height);
        if (!contents) return 0;
        [CATransaction begin];
        [CATransaction setDisableActions:YES];
        view.spare = next && [previous isKindOfClass:IOSurface.class] ? previous : nil;
        view.layer.contents = contents;
        [CATransaction commit];
        return view.layer.contents != nil;
    }
}

void YYPetDisplayID(uint32_t display, char *out, int size) {
    CFUUIDRef uuid = CGDisplayCreateUUIDFromDisplayID(display);
    if (!uuid) return;
    CFStringRef value = CFUUIDCreateString(NULL, uuid);
    if (value) {
        CFStringGetCString(value, out, size, kCFStringEncodingUTF8);
        CFRelease(value);
    }
    CFRelease(uuid);
}

void YYPetMenuCorners(uintptr_t handle) {
    NSWindow *panel = (__bridge NSWindow *)(void *)handle;
    panel.level = NSPopUpMenuWindowLevel;
    panel.acceptsMouseMovedEvents = YES;
    panel.animationBehavior = NSWindowAnimationBehaviorNone;
    panel.hasShadow = YES;
    NSView *view = panel.contentView;
    view.wantsLayer = YES;
    view.layer.cornerRadius = 16;
    view.layer.masksToBounds = YES;
    [panel invalidateShadow];
}
