package lyrics

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A Line is a line of timed lyrics, with its translation if any, and
// when each of its words is sung.
type Line struct {
	At          time.Duration
	End         time.Duration
	Text        string
	Translation string
	// Roman is how the line reads, in the Latin alphabet: NetEase's
	// romanization of Japanese, Korean and the like, syllable by syllable.
	Roman string
	Words []Word
	// Timed says the words carry their own times, as NetEase's word-timed
	// lyrics give them; else they share the line's time evenly.
	Timed bool
}

// A Word is a word of a line, or a character of Chinese or Japanese,
// with when it is sung.
type Word struct {
	Text       string
	Start, End time.Duration
}

var lrcTime = regexp.MustCompile(`\[(\d+):(\d+)(?:[.:](\d+))?\]`)

// parseLRCGo reads lyrics in the LRC format, as NetEase serves them: a line
// may carry several times, and credits come as lines of their own.
func parseLRCGo(lrc string) []Line {
	var out []Line
	for _, raw := range strings.Split(lrc, "\n") {
		times := lrcTime.FindAllStringSubmatchIndex(raw, -1)
		if len(times) == 0 {
			continue
		}
		text := strings.TrimSpace(raw[times[len(times)-1][1]:])
		for _, m := range times {
			at := clockAt(raw, m)
			out = append(out, Line{At: at, Text: text})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

var (
	yrcLine = regexp.MustCompile(`^\[(\d+),(\d+)\]`)
	yrcWord = regexp.MustCompile(`\((\d+),(\d+),\d+\)([^(]*)`)
)

// parseYRCGo reads NetEase's word-timed lyrics: a line is
// "[start,length](start,length,0)word(start,length,0)word…", in
// milliseconds. Credits come as lines of JSON, which it leaves out.
func parseYRCGo(yrc string) []Line {
	ms := func(s string) time.Duration {
		n, _ := strconv.Atoi(s)
		return time.Duration(n) * time.Millisecond
	}
	var out []Line
	for _, raw := range strings.Split(yrc, "\n") {
		m := yrcLine.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		l := Line{At: ms(m[1]), Timed: true}
		l.End = l.At + ms(m[2])
		for _, w := range yrcWord.FindAllStringSubmatch(raw[len(m[0]):], -1) {
			start := ms(w[1])
			word := Word{Text: w[3], Start: start, End: start + ms(w[2])}
			if strings.TrimSpace(word.Text) == "" {
				// A space between words: it belongs to the word before.
				if n := len(l.Words); n > 0 {
					l.Words[n-1].Text += " "
				}
				continue
			}
			l.Words = append(l.Words, word)
		}
		for _, w := range l.Words {
			l.Text += w.Text
		}
		l.Text = strings.TrimSpace(l.Text)
		if l.Text != "" {
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// Build makes the lines to show from what NetEase serves: the
// word-timed lyrics where there are some, else the timed lines, with the
// translation of each.
func Build(lrc, translation, yrc string) []Line {
	var lines []Line
	if yrc != "" {
		lines = parseYRC(yrc)
	}
	mode := buildTimed
	var notes, base []Line
	if translation != "" {
		notes = parseLRC(translation)
	}
	if len(lines) == 0 || len(notes) != 0 {
		plain := parseLRC(lrc)
		kept := 0
		for i := range plain {
			if plain[i].Text != "" {
				plain[kept] = plain[i]
				kept++
			}
		}
		plain = plain[:kept]
		if len(lines) == 0 {
			mode, lines = buildPlain, plain
		}
		if yrc != "" && len(notes) != 0 {
			base = plain
		}
	}
	if len(lines) == 0 {
		return nil
	}
	if mode == buildPlain || len(notes) != 0 {
		if !nativeDisplayPlan(lines, base, notes, mode) {
			buildDisplayGo(lines, base, notes, mode)
		}
	}
	if mode == buildPlain {
		spreadLines(lines)
	}
	return lines
}

const (
	buildPlain = iota
	buildTimed
	buildRoman
)

// buildDisplayGo applies the same plan when the installed library lacks
// the display operation. An occupied line still takes part in nearest().
func buildDisplayGo(lines, base, notes []Line, mode int) {
	if mode == buildPlain {
		for i := range lines {
			end := lines[i].At + 6*time.Second
			if i+1 < len(lines) {
				end = min(end, lines[i+1].At)
			}
			lines[i].End = end
		}
	}
	var used []bool
	if len(base) != 0 {
		used = make([]bool, len(notes))
	}
	for k, note := range notes {
		if note.Text == "" {
			continue
		}
		i := nearest(lines, note.At)
		if i < 0 {
			continue
		}
		if mode == buildRoman {
			if lines[i].Roman == "" {
				lines[i].Roman = note.Text
			}
		} else if lines[i].Translation == "" {
			lines[i].Translation = note.Text
			if used != nil {
				used[k] = true
			}
		}
	}
	if len(base) == 0 {
		return
	}
	// A translation can follow an LRC line several seconds away from the
	// YRC line. Only still-unused translations can follow this second route.
	of := make([]int, len(base))
	for k, note := range notes {
		if i := nearest(base, note.At); note.Text != "" && i >= 0 && of[i] == 0 {
			of[i] = k + 1
		}
	}
	pair, _, _ := align(lines, base)
	for i, j := range pair {
		if k := of[i] - 1; j >= 0 && k >= 0 && !used[k] && lines[j].Translation == "" {
			lines[j].Translation = notes[k].Text
			used[k] = true
		}
	}
}

// KeepTranslations gives the lines of more, word-timed lyrics from
// elsewhere, the translations of from, NetEase's, if it has any: each goes
// to the line of more of the same words, else the nearest its time, the
// sources' offset taken off (align), in place of more's own (Kugou's are
// often a machine's). Without any in from, more keeps its own.
func KeepTranslations(more, from []Line) []Line {
	if nativeKeepText(more, from, true) {
		return more
	}
	has := false
	for _, f := range from {
		has = has || f.Translation != ""
	}
	if has {
		for i := range more {
			more[i].Translation = ""
		}
	}
	return keepPairedText(more, from, has)
}

// KeepRoman gives the lines of more the romanizations of from, each to the
// line paired with it as translations are, where more has none of its own.
func KeepRoman(more, from []Line) []Line {
	if nativeKeepText(more, from, false) {
		return more
	}
	return keepPairedText(more, from, false)
}

func keepPairedText(more, from []Line, translations bool) []Line {
	pair, _, _ := align(more, from)
	for i, f := range from {
		best := pair[i]
		if best < 0 {
			continue
		}
		if translations && f.Translation != "" && more[best].Translation == "" {
			more[best].Translation = f.Translation
		}
		if f.Roman != "" && more[best].Roman == "" {
			more[best].Roman = f.Roman
		}
	}
	return more
}

// AddRoman pairs lines with the romanization roman, an LRC: each of its
// lines goes to the line nearest its time, as translations do.
func AddRoman(lines []Line, roman string) []Line {
	if len(lines) == 0 || roman == "" {
		return lines
	}
	notes := parseLRC(roman)
	if len(notes) != 0 && !nativeDisplayPlan(lines, nil, notes, buildRoman) {
		buildDisplayGo(lines, nil, notes, buildRoman)
	}
	return lines
}

// nearest returns the line of lines nearest at, within a second and a half,
// or -1.
func nearest(lines []Line, at time.Duration) int {
	best, bestGap := -1, 1500*time.Millisecond
	for i := range lines {
		gap := lines[i].At - at
		if gap < 0 {
			gap = -gap
		}
		if gap < bestGap {
			best, bestGap = i, gap
		}
	}
	return best
}

// mergeLyrics pairs timed lines with their translations, without words'
// own times.
func mergeLyrics(lrc, translation string) []Line {
	return Build(lrc, translation, "")
}

// spreadLines assigns estimated word times to the ordinary lines of one song.
func spreadLines(lines []Line) {
	if nativeSpread(lines) {
		return
	}
	for i := range lines {
		l := &lines[i]
		if l.needsWordTimes() {
			l.Words = SpreadWords(l.Text, l.At, l.End)
		}
	}
}

func (l *Line) needsWordTimes() bool { return !l.Timed && l.Text != "" && len(l.Words) == 0 }

// SpreadWords splits text into words, each Chinese, Japanese or Korean
// character one of them, and shares the time from start to end among them
// by their lengths, for lines whose words have no times of their own.
func SpreadWords(text string, start, end time.Duration) []Word {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			if cur.Len() > 0 {
				cur.WriteRune(' ')
				flush()
			}
		case isCJK(r):
			flush()
			words = append(words, string(r))
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	if len(words) == 0 {
		return nil
	}
	total := 0
	for _, w := range words {
		total += utf8.RuneCountInString(strings.TrimSpace(w))
	}
	// Singing takes most of the line, not the pause before the next.
	span := time.Duration(float64(end-start) * 0.85)
	out := make([]Word, len(words))
	at := start
	for i, w := range words {
		d := span * time.Duration(utf8.RuneCountInString(strings.TrimSpace(w))) / time.Duration(max(total, 1))
		out[i] = Word{Text: w, Start: at, End: at + d}
		at += d
	}
	return out
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// Untimed is when the lines of plain lyrics, without times, are sung:
// never, as far as Index sees, so none is ever lit.
const Untimed = 1000 * time.Hour

// IsPlain reports whether lines are plain lyrics, without times, to show
// as they are rather than follow the song.
func IsPlain(lines []Line) bool {
	return len(lines) > 0 && lines[0].At >= Untimed
}

// FromText makes the lines of lyrics a file carries: word-timed, when they
// are NetEase's word-timed lyrics or enhanced LRC (parseWordLRC); LRC,
// timed, when they have its times; else plain lines, one for each line of
// text.
func FromText(text string) []Line {
	if !strings.Contains(text, "[") {
		return parsePlain(text)
	}
	format := nativeTextFormat(text)
	if format == 0 {
		format = detectTextFormatGo(text)
	}
	if format == formatPlain {
		return parsePlain(text)
	}
	timed := strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	switch format {
	case formatYRC:
		return parseYRC(timed)
	case formatWordLRC:
		return parseWordLRC(timed)
	default:
		return Build(timed, "", "")
	}
}

func parsePlainGo(text string) []Line {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var lines []Line
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		t := strings.TrimSpace(raw)
		if t == "" && (len(lines) == 0 || lines[len(lines)-1].Text == "") {
			continue
		}
		lines = append(lines, Line{At: Untimed, End: Untimed, Text: t})
	}
	return lines
}

// Index returns the line sung at pos, or -1 before the first.
func Index(lines []Line, pos time.Duration) int {
	i := sort.Search(len(lines), func(i int) bool { return lines[i].At > pos })
	return i - 1
}

// A Quiet is a stretch of a song with nothing sung: its intro, an
// interlude, or its outro.
type Quiet struct {
	From, To time.Duration
}

// Quiets returns the stretches of a song length long, of at least least,
// in which none of lines is sung. Credits, as 作词 and 作曲, are not sung.
func Quiets(lines []Line, length, least time.Duration) []Quiet {
	if IsPlain(lines) {
		return nil
	}
	var out []Quiet
	add := func(from, to time.Duration) {
		if to-from >= least {
			out = append(out, Quiet{from, to})
		}
	}
	at := time.Duration(0)
	sung := false
	for _, l := range lines {
		if IsCredit(l.Text) {
			continue
		}
		add(at, l.At)
		at, sung = max(at, l.End), true
	}
	if sung && length > 0 {
		add(at, length)
	}
	return out
}

// creditNames are what credit lines begin with.
var creditNames = []string{"作词", "作曲", "编曲", "制作", "监制", "混音", "录音", "母带", "和声", "吉他", "贝斯", "鼓", "键盘", "弦乐", "出品", "发行", "OP", "SP", "词", "曲", "Lyrics", "Music", "Composer", "Arranger", "Producer"}

// IsCredit reports whether a line names who made the song, as "作词 :
// 林夕", rather than being sung.
func IsCredit(text string) bool {
	i := strings.IndexAny(text, ":：")
	if i <= 0 || utf8.RuneCountInString(text[:i]) > 12 {
		return false
	}
	head := strings.TrimSpace(text[:i])
	for _, n := range creditNames {
		// A name of one character, as 词, is the whole of the head.
		if head == n || utf8.RuneCountInString(n) > 1 && strings.HasPrefix(head, n) {
			return true
		}
	}
	return false
}
