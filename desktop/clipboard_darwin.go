package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#include <stdlib.h>
#include <string.h>

// 访达复制的文件在剪贴板里是文件 URL：取出路径，用换行连起来（文件名里带换行的极少见，
// 那一项拆开后找不到，会被 ClipboardFiles 跳过）。调用方负责 free。
static char *portideClipboardFiles(void) {
	@autoreleasepool {
		NSPasteboard *pb = [NSPasteboard generalPasteboard];
		NSArray *urls = [pb readObjectsForClasses:@[[NSURL class]]
		                                  options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
		if (urls.count == 0) return NULL;
		NSMutableArray *paths = [NSMutableArray arrayWithCapacity:urls.count];
		for (NSURL *u in urls) {
			if (u.path.length > 0) [paths addObject:u.path];
		}
		return strdup([[paths componentsJoinedByString:@"\n"] UTF8String]);
	}
}
*/
import "C"

import (
	"strings"
	"unsafe"
)

func clipboardFiles() []string {
	s := C.portideClipboardFiles()
	if s == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(s))
	return strings.Split(C.GoString(s), "\n")
}
