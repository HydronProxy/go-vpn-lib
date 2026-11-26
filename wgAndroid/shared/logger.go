package shared

// #cgo LDFLAGS: -llog
// #include <android/log.h>
import "C"

import (
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

type AndroidLogger struct {
	level C.int
	tag   string
}

func cstring(s string) *C.char {
	b, err := unix.BytePtrFromString(s)
	if err != nil {
		b := [1]C.char{}
		return &b[0]
	}
	return (*C.char)(unsafe.Pointer(b))
}

func (l AndroidLogger) Printf(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	C.__android_log_write(l.level, cstring(l.tag), cstring(msg))
	runtime.KeepAlive(msg)
}

func NewAndroidDebugLogger(tag string) AndroidLogger {
	return AndroidLogger{level: C.ANDROID_LOG_DEBUG, tag: tag}
}

func NewAndroidErrorLogger(tag string) AndroidLogger {
	return AndroidLogger{level: C.ANDROID_LOG_ERROR, tag: tag}
}

func init() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, unix.SIGUSR2)
	go func() {
		buf := make([]byte, os.Getpagesize())
		for range signals {
			n := runtime.Stack(buf, true)
			if n == len(buf) {
				n--
			}
			buf[n] = 0
			C.__android_log_write(C.ANDROID_LOG_ERROR, cstring("WireGuard/GoBackend/Stacktrace"), (*C.char)(unsafe.Pointer(&buf[0])))
		}
	}()
}
