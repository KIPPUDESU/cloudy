use std::{panic, slice};

const ADD: u8 = 1;
const NEXT: u8 = 2;
const FAIL: u8 = 3;
const RETRY: u8 = 4;
const REMOVE: u8 = 5;
const CLEAR: u8 = 6;
const DROP: u8 = 7;

// The planner owns only stable keys. Go keeps the corresponding payloads and
// the cancellation context, then applies the returned key order on its main
// thread. The four metadata words are status, waiting length, failed length,
// and the number of moved or removed entries.
#[allow(clippy::too_many_arguments)]
fn apply(
    op: u8,
    running: u64,
    waiting: &[u64],
    failed: &[u64],
    selected: &[u64],
    target: u64,
    out_running: &mut u64,
    out_waiting: &mut [u64],
    out_failed: &mut [u64],
    out_moved: &mut [u64],
    meta: &mut [usize; 4],
) -> Option<()> {
    if target == 0 && matches!(op, ADD | FAIL | REMOVE) {
        return None;
    }
    if waiting.len() > out_waiting.len()
        || failed.len() > out_failed.len()
        || selected.len() > out_moved.len()
    {
        return None;
    }

    let mut next_waiting = waiting.to_vec();
    let mut next_failed = failed.to_vec();
    let mut moved = Vec::new();
    let mut status = 0usize;
    *out_running = running;

    match op {
        ADD => {
            if running == target || waiting.contains(&target) {
                copy_state(
                    &next_waiting,
                    &next_failed,
                    &moved,
                    out_waiting,
                    out_failed,
                    out_moved,
                )?;
                meta[..4].copy_from_slice(&[0, next_waiting.len(), next_failed.len(), 0]);
                return Some(());
            }
            next_failed.retain(|&key| key != target);
            next_waiting.push(target);
            status = 1;
        }
        NEXT => {
            if running == 0 {
                if let Some(next) = (!next_waiting.is_empty()).then(|| next_waiting.remove(0)) {
                    *out_running = next;
                    status = 1;
                }
            }
        }
        FAIL => {
            if let Some(found) = next_failed.iter_mut().find(|key| **key == target) {
                *found = target;
            } else {
                next_failed.push(target);
            }
            status = 1;
        }
        RETRY => {
            let all = selected.is_empty();
            let mut kept = Vec::with_capacity(next_failed.len());
            for key in next_failed {
                if (all || selected.contains(&key))
                    && running != key
                    && !next_waiting.contains(&key)
                {
                    next_waiting.push(key);
                    moved.push(key);
                } else if all || selected.contains(&key) {
                    // A selected failed entry is forgotten even if another
                    // copy is already pending, matching the Go queue.
                } else {
                    kept.push(key);
                }
            }
            next_failed = kept;
            status = usize::from(!moved.is_empty());
        }
        REMOVE => {
            if running == target {
                status = 1; // running
            } else if let Some(pos) = next_waiting.iter().position(|&key| key == target) {
                next_waiting.remove(pos);
                status = 2; // waiting
                moved.push(target);
            } else if next_failed.contains(&target) {
                next_failed.retain(|&key| key != target);
                status = 3; // failed
                moved.push(target);
            }
        }
        CLEAR => {
            status = usize::from(running != 0);
            next_waiting.clear();
            next_failed.clear();
        }
        DROP => {
            let chosen = |key: u64| selected.contains(&key);
            let before_waiting = next_waiting.len();
            next_waiting.retain(|&key| !chosen(key));
            let before_failed = next_failed.len();
            next_failed.retain(|&key| !chosen(key));
            let removed = before_waiting - next_waiting.len() + before_failed - next_failed.len();
            status = usize::from(running != 0 && chosen(running));
            moved.extend(std::iter::repeat_n(0, removed));
        }
        _ => return None,
    }

    copy_state(
        &next_waiting,
        &next_failed,
        &moved,
        out_waiting,
        out_failed,
        out_moved,
    )?;
    meta[..4].copy_from_slice(&[status, next_waiting.len(), next_failed.len(), moved.len()]);
    Some(())
}

fn copy_state(
    waiting: &[u64],
    failed: &[u64],
    moved: &[u64],
    out_waiting: &mut [u64],
    out_failed: &mut [u64],
    out_moved: &mut [u64],
) -> Option<()> {
    if waiting.len() > out_waiting.len()
        || failed.len() > out_failed.len()
        || moved.len() > out_moved.len()
    {
        return None;
    }
    out_waiting[..waiting.len()].copy_from_slice(waiting);
    out_failed[..failed.len()].copy_from_slice(failed);
    out_moved[..moved.len()].copy_from_slice(moved);
    Some(())
}

/// Applies one queue transition using stable item keys. Returns 1 when the
/// input is valid and writes four metadata words to `meta`.
///
/// # Safety
/// All pointers refer to arrays of the declared lengths and remain valid for
/// the duration of the call. Output arrays have their declared capacities.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_jobs_apply_v1(
    op: u8,
    running: u64,
    waiting: *const u64,
    waiting_len: usize,
    failed: *const u64,
    failed_len: usize,
    selected: *const u64,
    selected_len: usize,
    target: u64,
    out_running: *mut u64,
    out_waiting: *mut u64,
    waiting_cap: usize,
    out_failed: *mut u64,
    failed_cap: usize,
    out_moved: *mut u64,
    moved_cap: usize,
    meta: *mut usize,
) -> u8 {
    let result = panic::catch_unwind(|| {
        if out_running.is_null()
            || meta.is_null()
            || (waiting_len > 0 && waiting.is_null())
            || (failed_len > 0 && failed.is_null())
            || (selected_len > 0 && selected.is_null())
            || (waiting_cap > 0 && out_waiting.is_null())
            || (failed_cap > 0 && out_failed.is_null())
            || (moved_cap > 0 && out_moved.is_null())
        {
            return None;
        }
        let waiting = if waiting_len == 0 {
            &[]
        } else {
            unsafe { slice::from_raw_parts(waiting, waiting_len) }
        };
        let failed = if failed_len == 0 {
            &[]
        } else {
            unsafe { slice::from_raw_parts(failed, failed_len) }
        };
        let selected = if selected_len == 0 {
            &[]
        } else {
            unsafe { slice::from_raw_parts(selected, selected_len) }
        };
        let out_waiting = if waiting_cap == 0 {
            &mut []
        } else {
            unsafe { slice::from_raw_parts_mut(out_waiting, waiting_cap) }
        };
        let out_failed = if failed_cap == 0 {
            &mut []
        } else {
            unsafe { slice::from_raw_parts_mut(out_failed, failed_cap) }
        };
        let out_moved = if moved_cap == 0 {
            &mut []
        } else {
            unsafe { slice::from_raw_parts_mut(out_moved, moved_cap) }
        };
        let out_running = unsafe { &mut *out_running };
        let meta = unsafe { &mut *(meta as *mut [usize; 4]) };
        apply(
            op,
            running,
            waiting,
            failed,
            selected,
            target,
            out_running,
            out_waiting,
            out_failed,
            out_moved,
            meta,
        )
    });
    u8::from(matches!(result, Ok(Some(()))))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn run(
        op: u8,
        running: u64,
        waiting: &[u64],
        failed: &[u64],
        selected: &[u64],
        target: u64,
    ) -> (u64, Vec<u64>, Vec<u64>, Vec<u64>, [usize; 4]) {
        let mut out_running = 0;
        let mut out_waiting = [0; 16];
        let mut out_failed = [0; 16];
        let mut out_moved = [0; 16];
        let mut meta = [0; 4];
        apply(
            op,
            running,
            waiting,
            failed,
            selected,
            target,
            &mut out_running,
            &mut out_waiting,
            &mut out_failed,
            &mut out_moved,
            &mut meta,
        )
        .unwrap();
        (
            out_running,
            out_waiting[..meta[1]].to_vec(),
            out_failed[..meta[2]].to_vec(),
            out_moved[..meta[3]].to_vec(),
            meta,
        )
    }

    #[test]
    fn add_deduplicates_and_retries_failed_key() {
        assert_eq!(run(ADD, 1, &[2], &[3, 4], &[], 3).1, vec![2, 3]);
        assert_eq!(run(ADD, 1, &[2], &[3], &[], 2).4[0], 0);
    }

    #[test]
    fn next_only_starts_when_idle() {
        assert_eq!(run(NEXT, 0, &[2, 3], &[], &[], 0).0, 2);
        assert_eq!(run(NEXT, 1, &[2, 3], &[], &[], 0).1, vec![2, 3]);
    }

    #[test]
    fn retry_moves_selected_in_failure_order() {
        let result = run(RETRY, 0, &[1], &[2, 3, 4], &[4, 2], 0);
        assert_eq!(result.1, vec![1, 2, 4]);
        assert_eq!(result.2, vec![3]);
        assert_eq!(result.3, vec![2, 4]);
    }

    #[test]
    fn remove_and_drop_report_running() {
        assert_eq!(run(REMOVE, 7, &[8], &[9], &[], 7).4[0], 1);
        let result = run(DROP, 7, &[8, 9], &[10], &[7, 9], 0);
        assert_eq!(result.1, vec![8]);
        assert_eq!(result.2, vec![10]);
        assert_eq!(result.4[0], 1);
        assert_eq!(result.4[3], 1);
    }
}
