package player

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/audio"
	"netease-music-mygo/internal/netease"
)

// Toggle, explicit play/pause and seek choose the same action on either side of the ABI.
func TestRustTransportDecisions(t *testing.T) {
	lib := useTestRustQueue(t)
	if lib.transport == nil {
		t.Fatal("missing native transport operation")
	}
	for _, tc := range []struct {
		command transportCommand
		state   transportState
		want    transportAction
	}{
		{transportToggle, 0, transportIdle},
		{transportToggle, stateQueued, transportLoad},
		{transportPlay, stateLoading | stateQueued, transportWantPlay},
		{transportToggle, statePlaying | stateLoading | stateRetry, transportCancelRetry},
		{transportPause, statePlaying | stateLoading, transportWantPause},
		{transportPause, statePlaying | stateQueued, transportWantPause},
		{transportPause, stateOutput, transportIdle},
		{transportPlay, stateOutput | statePlaying, transportIdle},
		{transportToggle, stateOutput, transportResume},
		{transportPause, stateOutput | statePlaying | stateSeeking, transportPauseOutput},
		{transportSeek, stateQueued | stateLoading, transportPendingSeek},
		{transportSeek, stateOutput | statePlaying, transportSeekNow},
		{transportSeek, stateOutput | stateOutputPlaying, transportSeekAfterPause},
		{transportSeek, stateOutput | stateSeeking, transportSeekAfterPause},
	} {
		native, accepted := nativeTransport(tc.command, tc.state)
		fallback := transportPlanGo(tc.command, tc.state)
		if !accepted || native != tc.want || fallback != tc.want {
			t.Errorf("command %d, state %#x: Rust %d (accepted %t), Go %d, want %d", tc.command, tc.state, native, accepted, fallback, tc.want)
		}
	}
}

// Commands retain pending seeks and cancel a paused retry even when the command symbol is missing or rejects the request.
func TestRustTransportCommands(t *testing.T) {
	lib := useTestRustQueue(t)
	if lib.transport == nil {
		t.Fatal("missing native transport operation")
	}
	for _, mode := range []string{"bundle", "old library", "invalid action", "resume without output"} {
		t.Run(mode, func(t *testing.T) {
			var calls [4]int
			engine := *lib
			engine.transport = func(command, state uint8) uint8 {
				calls[command]++
				switch mode {
				case "invalid action":
					return 255
				case "resume without output":
					return uint8(transportResume)
				}
				return lib.transport(command, state)
			}
			if mode == "old library" {
				engine.transport = nil
			}
			nativeQueue.Store(&engine)
			p := &Player{at: -1}
			p.TogglePlay()
			p.Seek(19 * time.Second)
			if p.Playing() || p.Loading() || p.Position() != 19*time.Second {
				t.Fatal("empty queue started or discarded the pending seek")
			}

			p.Cue([]netease.Track{{ID: 7}})
			p.loading = true
			p.SetPlaying(true)
			p.SetPlaying(true)
			if !p.Playing() || !p.Loading() || p.Position() != 19*time.Second {
				t.Fatal("explicit play changed a pending load or its seek")
			}
			p.TogglePlay()
			if p.Playing() || !p.Loading() {
				t.Fatal("pausing an ordinary load should keep loading the song")
			}
			p.SetPlaying(true)
			timer := time.NewTimer(time.Hour)
			defer timer.Stop()
			p.retryTimer = timer
			p.SetPlaying(false)
			if p.Playing() || p.Loading() || p.retryTimer != nil || p.Position() != 19*time.Second {
				t.Fatal("pause left a retry active or lost the seek target")
			}
			if mode != "old library" {
				for command, count := range calls {
					if count == 0 {
						t.Fatalf("public command %d bypassed planner", command)
					}
				}
			}
		})
	}
}

// A paused seek lands immediately, two in-flight seeks commit once, and replacing the song discards its old callback.
func TestRustTransportSeekSuperseded(t *testing.T) {
	lib := useTestRustQueue(t)
	if lib.transport == nil {
		t.Fatal("missing native transport operation")
	}
	synctest.Test(t, func(t *testing.T) {
		ch := make(chan func(), 8)
		out := audio.NewPlayer(silence{})
		defer out.Close()
		p := &Player{gen: 1, out: out, post: func(fn func()) { ch <- fn }}
		p.Cue([]netease.Track{{ID: 1}})
		p.Seek(5 * time.Second)
		if out.Position() != 5*time.Second || out.Playing() || p.seeking {
			t.Fatal("paused seek failed to land immediately")
		}

		// The output has been paused for the gap of a seek that is already in flight.
		p.seeking = true
		p.Seek(15 * time.Second)
		p.Seek(45 * time.Second)
		if p.Position() != 45*time.Second || out.Position() != 5*time.Second {
			t.Fatal("replacement seek did not keep the latest requested position")
		}
		changes := 0
		p.Changed = func() { changes++ }
		time.Sleep(seekGap)
		settleRetries(ch)
		if changes != 1 || p.seeking || out.Playing() || out.Position() != 45*time.Second {
			t.Fatalf("committed %d seeks, position %s", changes, out.Position())
		}

		p.seeking = true
		p.Seek(90 * time.Second)
		p.SetPlaying(true)
		if !p.Playing() || out.Playing() {
			t.Fatal("resuming before the pending seek landed restarted the old position")
		}
		p.Clear()
		p.Cue([]netease.Track{{ID: 2}})
		replacement := audio.NewPlayer(silence{})
		defer replacement.Close()
		p.out = replacement
		p.Seek(7 * time.Second)
		changes = 0
		time.Sleep(seekGap)
		settleRetries(ch)
		if changes != 0 || out.Position() != 45*time.Second || replacement.Position() != 7*time.Second || replacement.Playing() {
			t.Fatal("seek from the previous song changed the replacement")
		}
	})
}
