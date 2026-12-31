//go:build darwin

#import <AppKit/AppKit.h>

void *YYUsageIcon(const char *name, int *length) {
    @autoreleasepool {
        NSString *leaf = [[NSString stringWithUTF8String:name] stringByAppendingPathExtension:@"app"];
        for (NSString *dir in @[@"/Applications", @"/System/Applications", @"/System/Applications/Utilities", [NSHomeDirectory() stringByAppendingPathComponent:@"Applications"]]) {
            NSString *path = [dir stringByAppendingPathComponent:leaf];
            if (![[NSFileManager defaultManager] fileExistsAtPath:path]) continue;
            NSImage *icon = [NSWorkspace.sharedWorkspace iconForFile:path];
            if (!icon) continue;
            NSBitmapImageRep *bmp = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL pixelsWide:52 pixelsHigh:52 bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
            if (!bmp) continue;
#if !__has_feature(objc_arc)
            [bmp autorelease];
#endif
            [NSGraphicsContext saveGraphicsState];
            [NSGraphicsContext setCurrentContext:[NSGraphicsContext graphicsContextWithBitmapImageRep:bmp]];
            [icon drawInRect:NSMakeRect(0,0,52,52)];
            [NSGraphicsContext restoreGraphicsState];
            NSData *png = [bmp representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
            if (!png.length || png.length > 32768) return NULL;
            void *copy = malloc(png.length);
            if (copy) { memcpy(copy, png.bytes, png.length); *length = (int)png.length; }
            return copy;
        }
        return NULL;
    }
}
