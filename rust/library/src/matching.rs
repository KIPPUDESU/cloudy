use std::{collections::HashMap, ptr, slice};

use crate::byte_range;

#[repr(C)]
pub struct MatchRow {
    id: i64,
    duration: i64,
    key_end: usize,
}

struct Candidate {
    row: usize,
    duration: i64,
    next: usize,
}

pub struct MatchIndex {
    ids: HashMap<i64, usize>,
    // Each key points to a chain in source order, all held in one allocation.
    names: HashMap<Box<[u8]>, usize>,
    candidates: Vec<Candidate>,
}

const END: usize = usize::MAX;
const SLACK_MS: u64 = 2_000;

// Zero-length buffers may have null addresses at the ABI boundary.
unsafe fn input<'a, T>(p: *const T, len: usize) -> Option<&'a [T]> {
    byte_range(p, len)?;
    Some(if len == 0 {
        &[]
    } else {
        unsafe { slice::from_raw_parts(p, len) }
    })
}

/// Builds an immutable index. Rows are in lookup preference order; positive
/// IDs match exactly. Other rows carry a normalized title/artist key and a
/// duration in milliseconds. All retained data is copied before returning.
///
/// # Safety
/// Both input buffers must be readable for the stated lengths throughout
/// this call. The caller owns the returned handle; null indicates failure.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_library_match_new_v1(
    rows: *const MatchRow,
    count: usize,
    keys: *const u8,
    key_bytes: usize,
) -> *mut MatchIndex {
    let (Some(rows), Some(keys)) = (unsafe { input(rows, count) }, unsafe {
        input(keys, key_bytes)
    }) else {
        return ptr::null_mut();
    };
    let mut end = 0;
    let mut ids = 0;
    let mut names = 0;
    for row in rows {
        if row.key_end < end || row.key_end > keys.len() {
            return ptr::null_mut();
        }
        if row.id > 0 {
            ids += 1;
        } else if row.key_end > end && row.duration > 0 {
            names += 1;
        }
        end = row.key_end;
    }
    if end != keys.len() {
        return ptr::null_mut();
    }

    let mut index = MatchIndex {
        ids: HashMap::new(),
        names: HashMap::new(),
        candidates: Vec::new(),
    };
    if index.ids.try_reserve(ids).is_err()
        || index.names.try_reserve(names).is_err()
        || index.candidates.try_reserve_exact(names).is_err()
    {
        return ptr::null_mut();
    }
    // Inserting from the end lets the first ID win and puts earlier name
    // matches at the front without allocating a Vec for every single song.
    for (i, row) in rows.iter().enumerate().rev() {
        if row.id > 0 {
            index.ids.insert(row.id, i + 1);
        } else if row.duration > 0 {
            let start = if i == 0 { 0 } else { rows[i - 1].key_end };
            let key = &keys[start..row.key_end];
            if !key.is_empty() {
                let head = index.candidates.len();
                let next = match index.names.get_mut(key) {
                    Some(old) => std::mem::replace(old, head),
                    None => {
                        index.names.insert(key.into(), head);
                        END
                    }
                };
                index.candidates.push(Candidate {
                    row: i + 1,
                    duration: row.duration,
                    next,
                });
            }
        }
    }
    Box::into_raw(Box::new(index))
}

/// Returns a one-based source row, or zero if the song has no local match.
///
/// # Safety
/// The handle must be null or a live index created by match_new_v1. It may
/// be queried concurrently but cannot be dropped during this call. The key
/// must be readable for key_bytes bytes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_library_match_find_v1(
    handle: *const MatchIndex,
    id: i64,
    duration: i64,
    key: *const u8,
    key_bytes: usize,
) -> usize {
    let Some(index) = (unsafe { handle.as_ref() }) else {
        return 0;
    };
    if let Some(&row) = index.ids.get(&id) {
        return row;
    }
    if duration <= 0 || key_bytes == 0 {
        return 0;
    }
    let Some(key) = (unsafe { input(key, key_bytes) }) else {
        return 0;
    };
    let Some(mut head) = index.names.get(key).copied() else {
        return 0;
    };
    while head != END {
        let candidate = &index.candidates[head];
        if candidate.duration.abs_diff(duration) <= SLACK_MS {
            return candidate.row;
        }
        head = candidate.next;
    }
    0
}

/// Releases an index after its last reader.
///
/// # Safety
/// A non-null handle must have been returned by match_new_v1, have no
/// concurrent readers and be passed to this function exactly once.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_library_match_drop_v1(handle: *mut MatchIndex) {
    if !handle.is_null() {
        drop(unsafe { Box::from_raw(handle) });
    }
}
