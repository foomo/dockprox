//go:build darwin

package menubar

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>

// setAppAppearance sets the app's appearance by NSAppearance name, or
// follows the system with an empty name. Every window and the web view's
// prefers-color-scheme follow it.
static void setAppAppearance(const char *name) {
	@autoreleasepool {
		NSString *n = [NSString stringWithUTF8String:name];
		dispatch_async(dispatch_get_main_queue(), ^{
			NSApp.appearance = n.length > 0 ? [NSAppearance appearanceNamed:n] : nil;
		});
	}
}
*/
import "C"

import "unsafe"

// ApplyAppearance makes the app light, dark, or follow the system.
func ApplyAppearance(mode string) {
	name := ""

	switch mode {
	case AppearanceLight:
		name = "NSAppearanceNameAqua"
	case AppearanceDark:
		name = "NSAppearanceNameDarkAqua"
	}

	cs := C.CString(name)
	defer C.free(unsafe.Pointer(cs))

	C.setAppAppearance(cs)
}
