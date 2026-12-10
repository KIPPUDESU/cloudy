package player

// The transport ABI reads a snapshot of the player's state and returns one
// action. The main thread applies it to the current output and timers.
type transportCommand uint8
type transportState uint8
type transportAction uint8

const (
	transportToggle transportCommand = iota
	transportPlay
	transportPause
	transportSeek
)

const (
	stateOutput  transportState = 1 << iota
	statePlaying                // the listener's intent, including while loading
	stateLoading
	stateQueued
	stateRetry
	stateSeeking
	stateOutputPlaying // the device's actual state, needed only when seeking
)

const (
	transportIdle transportAction = iota
	transportLoad
	transportWantPlay
	transportWantPause
	transportCancelRetry
	transportResume
	transportPauseOutput
	transportPendingSeek
	transportSeekNow
	transportSeekAfterPause
)

func (p *Player) transportPlan(command transportCommand) transportAction {
	var s transportState
	if p.out != nil {
		s |= stateOutput
		if command == transportSeek && p.out.Playing() {
			s |= stateOutputPlaying
		}
	}
	if p.playing {
		s |= statePlaying
	}
	if p.loading {
		s |= stateLoading
	}
	if len(p.order) > 0 {
		s |= stateQueued
	}
	if p.retryTimer != nil {
		s |= stateRetry
	}
	if p.seeking {
		s |= stateSeeking
	}
	if action, ok := nativeTransport(command, s); ok {
		return action
	}
	return transportPlanGo(command, s)
}

func transportPlanGo(command transportCommand, s transportState) transportAction {
	if command == transportSeek {
		switch {
		case s&stateOutput == 0:
			return transportPendingSeek
		case s&(stateSeeking|stateOutputPlaying) != 0:
			return transportSeekAfterPause
		default:
			return transportSeekNow
		}
	}
	playing := s&statePlaying != 0
	if command == transportPlay && playing || command == transportPause && !playing {
		return transportIdle
	}
	switch {
	case s&stateOutput != 0:
		if playing {
			return transportPauseOutput
		}
		return transportResume
	case s&stateLoading != 0:
		if !playing {
			return transportWantPlay
		}
		if s&stateRetry != 0 {
			return transportCancelRetry
		}
		return transportWantPause
	case command == transportPause:
		return transportWantPause
	case s&stateQueued != 0:
		return transportLoad
	default:
		return transportIdle
	}
}
