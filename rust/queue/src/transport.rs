// Inputs and actions of the playback controls. The host owns the live
// output, runs fades and discards delayed seeks from older generations.
const TOGGLE: u8 = 0;
const PLAY: u8 = 1;
const PAUSE: u8 = 2;
const SEEK: u8 = 3;

const OUTPUT: u8 = 1;
const PLAYING: u8 = 2;
const LOADING: u8 = 4;
const QUEUED: u8 = 8;
const RETRY: u8 = 16;
const SEEKING: u8 = 32;
const OUTPUT_PLAYING: u8 = 64;

const IDLE: u8 = 0;
const LOAD: u8 = 1;
const WANT_PLAY: u8 = 2;
const WANT_PAUSE: u8 = 3;
const CANCEL_RETRY: u8 = 4;
const RESUME: u8 = 5;
const PAUSE_OUTPUT: u8 = 6;
const PENDING_SEEK: u8 = 7;
const SEEK_NOW: u8 = 8;
const SEEK_AFTER_PAUSE: u8 = 9;
const INVALID: u8 = u8::MAX;

#[unsafe(no_mangle)]
pub extern "C" fn cloudy_queue_transport_v1(command: u8, state: u8) -> u8 {
    if state & !(OUTPUT | PLAYING | LOADING | QUEUED | RETRY | SEEKING | OUTPUT_PLAYING) != 0 {
        return INVALID;
    }
    let has = |flag| state & flag != 0;
    match command {
        SEEK if !has(OUTPUT) => PENDING_SEEK,
        SEEK if has(SEEKING | OUTPUT_PLAYING) => SEEK_AFTER_PAUSE,
        SEEK => SEEK_NOW,
        PLAY if has(PLAYING) => IDLE,
        PAUSE if !has(PLAYING) => IDLE,
        TOGGLE | PLAY | PAUSE if has(OUTPUT) => {
            if has(PLAYING) {
                PAUSE_OUTPUT
            } else {
                RESUME
            }
        }
        TOGGLE | PLAY | PAUSE if has(LOADING) => {
            if !has(PLAYING) {
                WANT_PLAY
            } else if has(RETRY) {
                CANCEL_RETRY
            } else {
                WANT_PAUSE
            }
        }
        PAUSE => WANT_PAUSE,
        TOGGLE | PLAY if has(QUEUED) => LOAD,
        TOGGLE | PLAY => IDLE,
        _ => INVALID,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // An explicit request is idempotent, and pausing before output opens
    // cancels a scheduled retry while allowing a normal load to finish.
    #[test]
    fn pending_loads_follow_the_last_request() {
        let loading = PLAYING | LOADING | QUEUED;
        assert_eq!(cloudy_queue_transport_v1(PLAY, loading | RETRY), IDLE);
        assert_eq!(
            cloudy_queue_transport_v1(PAUSE, loading | RETRY),
            CANCEL_RETRY
        );
        assert_eq!(cloudy_queue_transport_v1(PAUSE, loading), WANT_PAUSE);
        assert_eq!(
            cloudy_queue_transport_v1(TOGGLE, LOADING | QUEUED),
            WANT_PLAY
        );
        assert_eq!(
            cloudy_queue_transport_v1(PAUSE, PLAYING | QUEUED),
            WANT_PAUSE
        );
        assert_eq!(cloudy_queue_transport_v1(TOGGLE, PLAYING | QUEUED), LOAD);
        assert_eq!(cloudy_queue_transport_v1(99, QUEUED), INVALID);
        assert_eq!(cloudy_queue_transport_v1(TOGGLE, 128), INVALID);
    }

    // The actual device and an outstanding seek decide when to jump,
    // independently of the user's play intent during a fade.
    #[test]
    fn a_second_seek_replaces_the_first() {
        assert_eq!(cloudy_queue_transport_v1(SEEK, PLAYING), PENDING_SEEK);
        assert_eq!(cloudy_queue_transport_v1(SEEK, OUTPUT | PLAYING), SEEK_NOW);
        assert_eq!(
            cloudy_queue_transport_v1(SEEK, OUTPUT | OUTPUT_PLAYING),
            SEEK_AFTER_PAUSE
        );
        assert_eq!(
            cloudy_queue_transport_v1(SEEK, OUTPUT | SEEKING),
            SEEK_AFTER_PAUSE
        );
    }
}
