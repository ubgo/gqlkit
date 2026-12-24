package commands_test

import (
	"runtime"
	"testing"
)

// G51: cobra keeps the completion of a flag for the life of the process, and
// with it the app. An app that has run is let go of, so that hundreds in one
// process leave what a few do.
func TestAMountedAppIsLetGoOf(t *testing.T) {
	left := func(apps int) int64 {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		for range apps {
			s := &session{t: t}
			if code := s.run("widget", "get", "w1"); code != 0 {
				t.Fatal(code, s.stderr.String())
			}
		}
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&after)
		return int64(after.HeapAlloc) - int64(before.HeapAlloc)
	}
	left(5) // what the first run makes for all
	if got := left(200); got > 4<<20 {
		t.Errorf("200 apps leave %d KB", got>>10)
	}
}
