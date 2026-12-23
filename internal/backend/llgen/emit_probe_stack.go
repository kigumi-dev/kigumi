package llgen

import midir "kigumi/internal/compiler/mir/ir"

// A frame past half a page can jump the guard page, so the overflow handler never sees the fault.
const probeFrameBytes = 2048

func (e *emitter) probesStack() bool {
	if e.freestanding {
		return false
	}
	switch e.layout.OS + "/" + e.layout.Arch {
	case "linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "android/amd64", "android/arm64", "ios/amd64", "ios/arm64":
		return true
	}
	return false
}

// bigFrame sums the direct locals kept on the machine stack; an async frame slot is in the future.
func (e *emitter) bigFrame(f *midir.Func) bool {
	var total int64
	for l, a := range e.direct {
		if f.Async && f.Slot[l] >= 0 {
			continue
		}
		total += a.Size
	}
	return total >= probeFrameBytes && e.probesStack()
}
