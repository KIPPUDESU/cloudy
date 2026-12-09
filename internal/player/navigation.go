package player

// Values shared with the macOS queue library's navigation ABI.
type navigationEvent uint8

const (
	navNext navigationEvent = iota
	navPrevious
	navEnded
	navStopAfter
)

// A nonnegative result is the row to load. Negative values describe what
// to do with the current song when another row is not to be loaded.
const (
	navIdle = -1 - iota
	navWait
	navPause
	navReplay
)

func (p *Player) navigation(event navigationEvent) int {
	again := event == navEnded && p.out != nil && p.Again()
	if at, ok := nativeNavigation(p, event, again); ok {
		return at
	}
	return p.navigationGo(event, again)
}

func (p *Player) navigationGo(event navigationEvent, again bool) int {
	switch event {
	case navPrevious:
		if len(p.order) == 0 {
			return navIdle
		}
		if p.at <= 0 {
			return len(p.order) - 1
		}
		return p.at - 1
	case navStopAfter:
		if at := p.nextPosition(); at >= 0 && p.repeat != RepeatOne {
			return at
		}
		return navPause
	case navEnded:
		switch {
		case again || p.repeat == RepeatOne:
			return navReplay
		case p.at+1 >= len(p.order) && p.feed != nil:
			return navWait
		case p.at+1 >= len(p.order) && p.repeat == RepeatOff:
			return navPause
		}
	}
	if len(p.order) == 0 {
		return navIdle
	}
	if at := p.nextPosition(); at >= 0 {
		return at
	}
	return navWait
}

func (p *Player) Next() {
	at := p.navigation(navNext)
	if at == navWait {
		p.stop()
		p.awaitFeed()
	} else if at >= 0 {
		p.load(at)
	}
}

// Prev plays the track before this one, however far this one has played:
// once a few seconds in, going back to its start only kept the listener
// pressing twice.
func (p *Player) Prev() {
	if at := p.navigation(navPrevious); at >= 0 {
		p.loadSkipping(at, 0, true, 0, -1)
	}
}

func (p *Player) ended() {
	p.tellListened(true)
	event := navEnded
	if p.StopAfterSong {
		p.StopAfterSong = false
		if p.SongStopped != nil {
			p.SongStopped()
		}
		// The callback may change the queue or repeat mode.
		event = navStopAfter
	}
	switch at := p.navigation(event); at {
	case navIdle:
	case navWait:
		p.awaitFeed()
	case navPause:
		p.playing = false
		p.sync()
	case navReplay:
		if p.Again() {
			p.again = 0
		}
		// Each time round is a listen of its own, told as it ends.
		p.heardGen = 0
		p.out.Seek(0)
		p.out.Play()
		p.fade.fade(1, fadeIn, nil)
		p.sync()
	default:
		p.loadSkipping(at, 0, event != navStopAfter, 0, 1)
	}
}
