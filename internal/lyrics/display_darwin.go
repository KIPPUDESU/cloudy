package lyrics

import (
	"time"
	"unsafe"
)

// A display operation returns source indices so Go keeps the original
// strings and the caller's word slices, including words with real timing.
type displayRow struct {
	end  time.Duration
	note int
}
type nativeDisplay func(rows *alignRow, target, base, annotation, mode uintptr, out *displayRow) uint8

func nativeDisplayPlan(lines, base, notes []Line, mode int) bool {
	lib := nativeLyrics.Load()
	if lib == nil || lib.displayLines == nil {
		return false
	}
	rows := make([]alignRow, 0, len(lines)+len(base)+len(notes))
	if len(base) != 0 {
		keys := make(map[string]uintptr, len(lines))
		rows = appendAlignRows(rows, lines, keys)
		rows = appendAlignRows(rows, base, keys)
	} else {
		for i := range lines {
			var occupied uintptr
			if mode == buildRoman && lines[i].Roman != "" {
				occupied = 1
			}
			rows = append(rows, alignRow{lines[i].At, occupied})
		}
	}
	for _, note := range notes {
		var hasText uintptr
		if note.Text != "" {
			hasText = 1
		}
		rows = append(rows, alignRow{note.At, hasText})
	}
	plan := make([]displayRow, len(lines))
	if lib.displayLines(unsafe.SliceData(rows), uintptr(len(lines)), uintptr(len(base)), uintptr(len(notes)),
		uintptr(mode), unsafe.SliceData(plan)) == 0 {
		return false
	}
	// A rejected plan must leave caller-owned lines untouched for the fallback.
	for i, row := range plan {
		if row.note < -1 || row.note >= len(notes) || (row.note >= 0 &&
			(notes[row.note].Text == "" || (mode == buildRoman && lines[i].Roman != ""))) {
			return false
		}
	}
	for i, row := range plan {
		if mode == buildPlain {
			lines[i].End = row.end
		}
		if row.note >= 0 {
			if mode == buildRoman {
				lines[i].Roman = notes[row.note].Text
			} else {
				lines[i].Translation = notes[row.note].Text
			}
		}
	}
	return true
}
