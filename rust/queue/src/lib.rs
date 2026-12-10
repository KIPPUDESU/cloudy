mod append;
mod edit;
mod navigation;
mod order;
mod shuffle;
mod transport;

use std::{collections::HashMap, panic, slice};

const HEADER: usize = 4;

// Each requested ID takes its first catalog entry. Only that entry's first
// occurrence in play order moves, including for queues restored with duplicates.
fn place_next(
    queue: &[i64],
    requested: &[i64],
    order: &[usize],
    at: isize,
    current: i64,
    out: &mut [isize],
) -> Option<()> {
    if at < -1 || at >= order.len() as isize {
        return None;
    }
    let mut index = HashMap::with_capacity(queue.len());
    for (i, &id) in queue.iter().enumerate() {
        index.entry(id).or_insert(i);
    }
    let mut move_first = vec![false; queue.len()];
    let mut picked = Vec::with_capacity(requested.len());
    let mut added = 0;
    for (i, &id) in requested.iter().enumerate() {
        if id == current {
            continue;
        }
        match index.insert(id, usize::MAX) {
            Some(usize::MAX) => continue, // already picked by this request
            Some(k) => {
                move_first[k] = true;
                picked.push(k as isize);
            }
            None => {
                out[HEADER + added] = i as isize;
                picked.push((queue.len() + added) as isize);
                added += 1;
            }
        }
    }
    if picked.is_empty() {
        out[..HEADER].copy_from_slice(&[0, at, 0, 0]);
        return Some(());
    }

    let result = &mut out[HEADER + added..];
    let mut new_at = at;
    let mut kept = 0;
    for (i, &k) in order.iter().enumerate() {
        if std::mem::take(move_first.get_mut(k)?) {
            if (i as isize) < at {
                new_at -= 1;
            }
        } else {
            result[kept] = k as isize;
            kept += 1;
        }
    }
    let insert = (new_at + 1) as usize;
    if insert > kept {
        return None;
    }
    result.copy_within(insert..kept, insert + picked.len());
    result[insert..insert + picked.len()].copy_from_slice(&picked);
    out[..HEADER].copy_from_slice(&[
        picked.len() as isize,
        new_at,
        added as isize,
        (kept + picked.len()) as isize,
    ]);
    Some(())
}

/// Plans one "play next" request. IDs holds the queue IDs, then requested
/// IDs. The output starts with placed count, new position, append count and
/// order length, then indices to append from the request and the final order.
/// Returns one on success. The caller discards the output on failure.
///
/// # Safety
/// ids and order must point to readable arrays of the indicated lengths;
/// either may be null for zero length. out must be separate writable storage
/// of 4 + ordered + 2 * requested machine words for the duration of this call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_queue_place_next_v1(
    ids: *const i64,
    queued: usize,
    requested: usize,
    order: *const usize,
    ordered: usize,
    at: isize,
    current: i64,
    out: *mut isize,
) -> u8 {
    let Some(n_ids) = queued.checked_add(requested) else {
        return 0;
    };
    let Some(n_out) = requested
        .checked_mul(2)
        .and_then(|n| n.checked_add(ordered))
        .and_then(|n| n.checked_add(HEADER))
    else {
        return 0;
    };
    if out.is_null()
        || n_ids > isize::MAX as usize / size_of::<i64>()
        || n_out > isize::MAX as usize / size_of::<isize>()
        || (n_ids > 0 && ids.is_null())
        || (ordered > 0 && order.is_null())
    {
        return 0;
    }
    let planned = panic::catch_unwind(|| {
        let ids = if n_ids == 0 {
            &[]
        } else {
            unsafe { slice::from_raw_parts(ids, n_ids) }
        };
        let order = if ordered == 0 {
            &[]
        } else {
            unsafe { slice::from_raw_parts(order, ordered) }
        };
        let out = unsafe { slice::from_raw_parts_mut(out, n_out) };
        let (queue, requested) = ids.split_at(queued);
        place_next(queue, requested, order, at, current, out)
    });
    u8::from(matches!(planned, Ok(Some(()))))
}

#[cfg(test)]
mod tests {
    use super::*;

    // Duplicate catalog and order entries move only the first matching instance.
    #[test]
    fn move_existing_and_append_first_new_request() {
        let mut out = [0; 32];
        place_next(
            &[11, 22, 11, 33],
            &[11, 55, 11, 22, 55],
            &[0, 2, 3, 1, 0],
            3,
            22,
            &mut out,
        )
        .unwrap();
        assert_eq!(&out[..11], &[2, 2, 1, 6, 1, 2, 3, 1, 0, 4, 0]);
    }

    // An idle queue skips the zero ID and admits existing but unordered songs.
    #[test]
    fn idle_queue() {
        let mut out = [0; 16];
        place_next(&[2], &[0, 5, 2], &[], -1, 0, &mut out).unwrap();
        assert_eq!(&out[..7], &[2, -1, 1, 2, 1, 1, 0]);
    }

    // An invalid order returns failure instead of publishing a partial plan.
    #[test]
    fn invalid_order_index() {
        let mut out = [0; 8];
        assert!(place_next(&[1], &[2], &[3], 0, 1, &mut out).is_none());
    }
}
