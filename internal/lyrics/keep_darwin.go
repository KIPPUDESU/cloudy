package lyrics

import "unsafe"

// A negative source keeps the current field (-1) or clears it (-2).
type annotationSources struct{ translation, roman int }
type nativeKeep func(rows *alignRow, flags *byte, to, from uintptr, translations uint8, out *annotationSources) uint8

// The compatibility loop observes earlier writes when callers pass overlapping
// slices. A plan for two independent sources must not change that behavior.
func nativeKeepText(more, from []Line, translations bool) bool {
	if len(more) == 0 || len(from) == 0 {
		return true
	}
	lib := nativeLyrics.Load()
	if lib == nil || lib.keepText == nil {
		return false
	}
	a, b := uintptr(unsafe.Pointer(unsafe.SliceData(more))), uintptr(unsafe.Pointer(unsafe.SliceData(from)))
	size := unsafe.Sizeof(Line{})
	if a < b+uintptr(len(from))*size && b < a+uintptr(len(more))*size {
		return false
	}
	flags := make([]byte, len(more)+len(from))
	var supplied byte
	for i := range from {
		var flag byte
		if from[i].Translation != "" {
			flag |= 1
		}
		if from[i].Roman != "" {
			flag |= 2
		}
		flags[len(more)+i] = flag
		supplied |= flag
	}
	replaceTranslations := translations && supplied&1 != 0
	if !replaceTranslations && supplied&2 == 0 {
		return true
	}
	for i := range more {
		if more[i].Roman != "" {
			flags[i] = 2
		}
	}
	keys := make(map[string]uintptr, len(more))
	rows := appendAlignRows(make([]alignRow, 0, len(flags)), more, keys)
	rows = appendAlignRows(rows, from, keys)
	plan := make([]annotationSources, len(more))
	var replace uint8
	if replaceTranslations {
		replace = 1
	}
	if lib.keepText(unsafe.SliceData(rows), unsafe.SliceData(flags), uintptr(len(more)), uintptr(len(from)), replace, unsafe.SliceData(plan)) == 0 {
		return false
	}
	for i, src := range plan {
		if src.translation < -2 || src.translation >= len(from) || src.roman < -1 || src.roman >= len(from) {
			return false
		}
		modifiesTranslation := src.translation != -1
		if modifiesTranslation != replaceTranslations || (src.translation >= 0 && from[src.translation].Translation == "") {
			return false
		}
		if src.roman >= 0 && (more[i].Roman != "" || from[src.roman].Roman == "") {
			return false
		}
	}
	for i, src := range plan {
		if src.translation >= 0 {
			more[i].Translation = from[src.translation].Translation
		} else if src.translation == -2 {
			more[i].Translation = ""
		}
		if src.roman >= 0 {
			more[i].Roman = from[src.roman].Roman
		}
	}
	return true
}
