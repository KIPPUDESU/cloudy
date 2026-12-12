package lyrics

import (
	"testing"
	"time"
)

func TestWordLRC(t *testing.T) {
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	lines := FromText("[ti:test]\n[00:12.00]<00:12.00>Why <00:12.40>do <00:12.80>the <00:13.10>stars<00:14.00>\n[00:15.00]第二句没有逐字\n[00:20.00]<00:20.00>爱<00:21.50>你<00:22.00>\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
	l := lines[0]
	if !l.Timed || l.Text != "Why do the stars" || len(l.Words) != 4 {
		t.Fatalf("line 1: %+v", l)
	}
	want := []Word{{"Why ", ms(12000), ms(12400)}, {"do ", ms(12400), ms(12800)}, {"the ", ms(12800), ms(13100)}, {"stars", ms(13100), ms(14000)}}
	for i, w := range want {
		if l.Words[i] != w {
			t.Errorf("word %d: %+v, want %+v", i, l.Words[i], w)
		}
	}
	if lines[1].Timed || lines[1].Text != "第二句没有逐字" || len(lines[1].Words) == 0 {
		t.Errorf("line 2, timed by line: %+v", lines[1])
	}
	if w := lines[2].Words; len(w) != 2 || w[0] != (Word{"爱", ms(20000), ms(21500)}) || w[1] != (Word{"你", ms(21500), ms(22000)}) {
		t.Errorf("line 3: %+v", lines[2].Words)
	}
}

// The last word with no time after it ends with the line.
func TestWordLRCLastWordEnds(t *testing.T) {
	lines := FromText("[00:01.00]<00:01.00>one <00:01.50>two\n[00:03.00]<00:03.00>three")
	if got := lines[0].Words[1].End; got != 3*time.Second {
		t.Errorf("two ends at %v, want with the next line at 3s", got)
	}
}

func TestFromTextYRC(t *testing.T) {
	lines := FromText("[1000,2000](1000,500,0)你(1500,1500,0)好\n")
	if len(lines) != 1 || !lines[0].Timed || lines[0].Text != "你好" || len(lines[0].Words) != 2 {
		t.Fatalf("got %+v", lines)
	}
}

func TestWordLRCBilingualSameTime(t *testing.T) {
	text := "[01:44.322]<01:44.322>出<01:44.498>会<01:44.658>っ<01:44.804>た\n" +
		"[01:44.322]<01:44.322>❤️从相遇那一刻起❤️<01:50.550>\n" +
		"[01:50.552]<01:50.552>み<01:50.633>ん<01:50.963>な\n" +
		"[01:50.552]<01:50.552>❤️我们始终带着笑容❤️<01:56.800>\n"
	lines := FromText(text)
	if len(lines) != 2 {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
	if lines[0].Text != "出会った" || lines[0].Translation != "❤️从相遇那一刻起❤️" {
		t.Errorf("line 0: %+v", lines[0])
	}
	if lines[1].Text != "みんな" || lines[1].Translation != "❤️我们始终带着笑容❤️" {
		t.Errorf("line 1: %+v", lines[1])
	}
	if idx := Index(lines, 105*time.Second); idx != 0 {
		t.Errorf("Index at 105s = %d, want 0 (original line)", idx)
	}
}

// The word-timed line is the line, the other its translation, whichever
// comes first; a first word sung ahead of the bracket's time still pairs.
func TestWordLRCBilingualOrder(t *testing.T) {
	text := "[00:10.00]译文在前\n" +
		"[00:10.00]<00:09.80>原<00:10.40>文<00:11.00>\n" +
		"[00:12.00]第二句\n" +
		"[00:12.00]<00:12.00>二<00:12.50>句<00:13.00>\n"
	lines := FromText(text)
	if len(lines) != 2 {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
	if l := lines[0]; l.Text != "原文" || l.Translation != "译文在前" || !l.Timed || len(l.Words) != 2 || l.At != 9800*time.Millisecond {
		t.Errorf("line 0: %+v", l)
	}
	if l := lines[1]; l.Text != "二句" || l.Translation != "第二句" {
		t.Errorf("line 1: %+v", l)
	}
}

// Japanese, how it reads, and Chinese, at one time: all three in one line.
func TestLRCThreeAtOnce(t *testing.T) {
	lines := FromText("[00:01.00]君の名は\n[00:01.00]kimi no na wa\n[00:01.00]你的名字\n" +
		"[00:05.00]夢\n[00:05.00]yume\n[00:05.00]梦\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
	if l := lines[0]; l.Text != "君の名は" || l.Roman != "kimi no na wa" || l.Translation != "你的名字" {
		t.Errorf("line 0: %+v", l)
	}
	if Index(lines, 2*time.Second) != 0 {
		t.Errorf("Index at 2s = %d", Index(lines, 2*time.Second))
	}
}

// A duet's two voices at once, in a file of one language, stay two lines.
func TestLRCDuetStays(t *testing.T) {
	lines := FromText("[00:01.00]第一句\n[00:03.00]第二句\n[00:05.00]男：我在这里\n[00:05.00]女：我也在这里\n[00:07.00]第四句\n")
	if len(lines) != 5 {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
	for _, l := range lines {
		if l.Translation != "" {
			t.Errorf("translation made up: %+v", l)
		}
	}
}

// NetEase's lyrics keep their lines as they come: its translation is its
// own (tlyric).
func TestBuildKeepsSameTimeLines(t *testing.T) {
	lines := Build("[00:01.00]一\n[00:01.00]二\n[00:03.00]三\n", "[00:01.00]one\n", "")
	if len(lines) != 3 {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
	if lines[0].Translation != "one" && lines[1].Translation != "one" {
		t.Errorf("translation lost: %+v", lines)
	}
}
