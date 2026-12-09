use std::{panic, slice};

// Select rows in the order requested, then insert them just before the
// target's position among the unselected rows.
fn reorder(ordered: usize, rows: &[isize], to: isize, out: &mut [isize]) {
    let mut moving = vec![false; ordered];
    let mut picked = Vec::with_capacity(rows.len().min(ordered));
    for &row in rows {
        if let Some(seen) = moving.get_mut(row as usize) {
            if !std::mem::replace(seen, true) {
                picked.push(row);
            }
        }
    }

    let boundary = (to.max(0) as usize).min(ordered);
    let mut kept = 0;
    let mut insert = 0;
    for (row, selected) in moving.into_iter().enumerate() {
        if !selected {
            out[kept] = row as isize;
            kept += 1;
            insert += usize::from(row < boundary);
        }
    }
    out.copy_within(insert..kept, insert + picked.len());
    out[insert..insert + picked.len()].copy_from_slice(&picked);
}

const MAX_WORDS: usize = isize::MAX as usize / size_of::<isize>();

/// Writes a permutation of the input rows, in their new order.
///
/// # Safety
/// rows must address count readable words and out must address ordered
/// separate writable words. Either may be null for zero length.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_queue_reorder_v1(
    ordered: usize,
    rows: *const isize,
    count: usize,
    to: isize,
    out: *mut isize,
) -> u8 {
    if ordered > MAX_WORDS || count > MAX_WORDS || (count > 0 && rows.is_null()) {
        return 0;
    }
    if ordered == 0 {
        return 1;
    }
    if out.is_null() {
        return 0;
    }
    let rows = if count == 0 {
        &[]
    } else {
        unsafe { slice::from_raw_parts(rows, count) }
    };
    u8::from(
        panic::catch_unwind(|| {
            reorder(ordered, rows, to, unsafe {
                slice::from_raw_parts_mut(out, ordered)
            })
        })
        .is_ok(),
    )
}

/// Compacts and renumbers a play order in place after checking all indices.
/// Returns zero without changing the array if the edit cannot be applied.
///
/// # Safety
/// order must address ordered exclusively writable words for this call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_queue_remove_v1(
    order: *mut isize,
    ordered: usize,
    queued: usize,
    pos: isize,
) -> u8 {
    if order.is_null() || ordered > MAX_WORDS || pos as usize >= ordered {
        return 0;
    }
    let order = unsafe { slice::from_raw_parts_mut(order, ordered) };
    if order.iter().any(|&k| k as usize >= queued) {
        return 0;
    }
    let (before, tail) = order.split_at_mut(pos as usize);
    let removed = tail[0];
    for k in before {
        *k -= isize::from(*k > removed);
    }
    for i in 1..tail.len() {
        let k = tail[i];
        tail[i - 1] = k - isize::from(k > removed);
    }
    *tail.last_mut().unwrap() = 0;
    1
}

#[cfg(test)]
mod tests {
    use super::*;

    // A bad catalog reference after the deleted row must leave the entire order intact.
    #[test]
    fn invalid_removal_leaves_input_untouched() {
        let mut order = [2, 0, 1, -1];
        let ok = unsafe { cloudy_queue_remove_v1(order.as_mut_ptr(), order.len(), 3, 1) };
        assert_eq!(ok, 0);
        assert_eq!(order, [2, 0, 1, -1]);
    }
}
