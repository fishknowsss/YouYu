//go:build darwin

#import <AppKit/AppKit.h>
#import <CoreText/CoreText.h>

static void drawLabel(CGContextRef ctx, NSString *text, NSFont *font, CGFloat x, CGFloat y, BOOL trailing) {
    NSDictionary *attributes = @{NSFontAttributeName: font, NSForegroundColorAttributeName: NSColor.blackColor};
    NSAttributedString *label = [[NSAttributedString alloc] initWithString:text attributes:attributes];
    CTLineRef line = CTLineCreateWithAttributedString((__bridge CFAttributedStringRef)label);
    if (trailing) x -= CTLineGetTypographicBounds(line, NULL, NULL, NULL);
    CGContextSetTextPosition(ctx, round(x * 2) / 2, y);
    CTLineDraw(line, ctx);
    CFRelease(line);
}

static void drawRate(CGContextRef ctx, const char *speed, CGFloat baseline, BOOL down) {
    NSString *label = [NSString stringWithUTF8String:speed];
    NSUInteger suffix = label.length - 1;
    CGFloat center = baseline + 3.5, direction = down ? -1 : 1;
    CGFloat tip = center + 3 * direction;
    CGContextSetLineWidth(ctx, 1.0);
    CGContextSetLineCap(ctx, kCGLineCapRound);
    CGContextSetLineJoin(ctx, kCGLineJoinRound);
    CGContextMoveToPoint(ctx, 22, center - 3 * direction);
    CGContextAddLineToPoint(ctx, 22, tip);
    CGContextMoveToPoint(ctx, 19.75, tip - 2.25 * direction);
    CGContextAddLineToPoint(ctx, 22, tip);
    CGContextAddLineToPoint(ctx, 24.25, tip - 2.25 * direction);
    CGContextStrokePath(ctx);
    NSFont *digits = [NSFont monospacedDigitSystemFontOfSize:9 weight:NSFontWeightSemibold];
    drawLabel(ctx, [label substringToIndex:suffix], digits, 48, baseline, YES);
    CGContextSetAlpha(ctx, 0.82);
    drawLabel(ctx, [label substringFromIndex:suffix], [NSFont systemFontOfSize:9 weight:NSFontWeightMedium], 49.5, baseline, NO);
    CGContextSetAlpha(ctx, 1);
}

// MyGo fits template images to 18 points. Keep both rows and the logo in the
// same image so AppKit tints the whole button on dark backgrounds and presses.
void *YYSpeedIcon(const void *icon, int length, const char *down, const char *up, int *size) {
    @autoreleasepool {
        NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
            pixelsWide:116 pixelsHigh:36 bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES
            isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
        NSGraphicsContext *graphics = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
        if (!graphics) return NULL;
        [NSGraphicsContext saveGraphicsState];
        NSGraphicsContext.currentContext = graphics;
        CGContextRef ctx = graphics.CGContext;
        CGContextClearRect(ctx, CGRectMake(0, 0, 116, 36));
        CGContextScaleCTM(ctx, 2, 2);
        NSImage *logo = [[NSImage alloc] initWithData:[NSData dataWithBytes:icon length:length]];
        [logo drawInRect:NSMakeRect(0, 0, 18, 18)];
        CGContextSetTextMatrix(ctx, CGAffineTransformIdentity);
        drawRate(ctx, down, 10.5, YES);
        drawRate(ctx, up, 1.5, NO);
        [NSGraphicsContext restoreGraphicsState];
        NSData *data = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        if (!data.length) return NULL;
        void *out = malloc(data.length);
        if (out) {
            memcpy(out, data.bytes, data.length);
            *size = (int)data.length;
        }
        return out;
    }
}
