// Go owns playback, the feed and callbacks. This ABI returns a row in play
// order or one of the four actions it can take without loading another row.
const NEXT: u8 = 0;
const PREVIOUS: u8 = 1;
const ENDED: u8 = 2;
const STOP_AFTER: u8 = 3;
const REPEAT_OFF: isize = 0;
const REPEAT_ONE: isize = 2;

const IDLE: isize = -1;
const WAIT: isize = -2;
const PAUSE: isize = -3;
const REPLAY: isize = -4;
const INVALID: isize = -5;

#[unsafe(no_mangle)]
pub extern "C" fn cloudy_queue_navigate_v1(
    event: u8,
    at: isize,
    count: isize,
    repeat: isize,
    feed: u8,
    again: u8,
) -> isize {
    if count < 0 || at < -1 || (count > 0 && at >= count) {
        return INVALID;
    }
    let end = at >= count - 1;
    let next = if count == 0 {
        IDLE
    } else if !end {
        at + 1
    } else if feed != 0 {
        WAIT
    } else {
        0
    };
    match event {
        NEXT => next,
        PREVIOUS if count == 0 => IDLE,
        PREVIOUS if at <= 0 => count - 1,
        PREVIOUS => at - 1,
        ENDED if again != 0 || repeat == REPEAT_ONE => REPLAY,
        ENDED if end && feed != 0 => WAIT,
        ENDED if end && repeat == REPEAT_OFF => PAUSE,
        ENDED => next,
        STOP_AFTER if next >= 0 && repeat != REPEAT_ONE => next,
        STOP_AFTER => PAUSE,
        _ => INVALID,
    }
}
