use std::{collections::HashSet, panic, slice};

// Only IDs in the request can be added. Removing an ID when it is taken
// keeps the first track's metadata even if later items have the same ID.
fn append(queued: &[i64], requested: &mut [i64]) -> Option<usize> {
    // A radio usually returns just a few tracks. Scanning the packed IDs
    // directly avoids building a hash table for those requests.
    const SHORT: usize = 8;
    if requested.len() <= SHORT {
        let mut fresh = [0; SHORT];
        let mut added = 0;
        for i in 0..requested.len() {
            let id = requested[i];
            if !fresh[..added].contains(&id) && !queued.contains(&id) {
                fresh[added] = id;
                requested[added] = i as i64;
                added += 1;
            }
        }
        return Some(added);
    }

    // Most of a large queue is unrelated to the request. The bit for an
    // ID's low twelve bits rules it out before looking up the full ID.
    let bit = |id: i64| ((id as usize >> 6) & 63, 1u64 << (id as u64 & 63));
    let mut filter = [0u64; 64];
    let mut missing = HashSet::new();
    missing.try_reserve(requested.len()).ok()?;
    for &id in requested.iter() {
        let (word, mask) = bit(id);
        filter[word] |= mask;
        missing.insert(id);
    }
    for &id in queued {
        let (word, mask) = bit(id);
        if filter[word] & mask != 0 && missing.remove(&id) && missing.is_empty() {
            return Some(0);
        }
    }
    let mut added = 0;
    for i in 0..requested.len() {
        if missing.remove(&requested[i]) {
            requested[added] = i as i64;
            added += 1;
        }
    }
    Some(added)
}

/// Returns the number of new tracks or -1 on failure. IDs contain the
/// catalog followed by the request. On success the first returned-count
/// words of the request hold the accepted request positions in order.
///
/// # Safety
/// ids must address queued + requested aligned, initialized i64 values
/// exclusively available for this call. For an empty request it is unused.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_queue_append_v1(
    ids: *mut i64,
    queued: usize,
    requested: usize,
) -> isize {
    if requested == 0 {
        return 0;
    }
    let Some(len) = queued.checked_add(requested) else {
        return -1;
    };
    if ids.is_null()
        || !ids.is_aligned()
        || len > isize::MAX as usize / size_of::<i64>()
        || ids.addr().checked_add(len * size_of::<i64>()).is_none()
    {
        return -1;
    }
    panic::catch_unwind(|| {
        let ids = unsafe { slice::from_raw_parts_mut(ids, len) };
        let (catalog, request) = ids.split_at_mut(queued);
        append(catalog, request)
    })
    .ok()
    .flatten()
    .map_or(-1, |n| n as isize)
}

#[cfg(test)]
mod tests {
    use super::*;

    // Both scan and hash paths return the first position of each new ID. IDs
    // sharing the same filter bit still have independent full-width keys.
    #[test]
    fn accepts_first_new_track_in_order() {
        let queue = [-2, 71, 71, i64::MIN];
        for input in [
            &[0, -2, i64::MAX, 0, -5, 71][..],
            &[0, -2, i64::MAX, 0, -5, 71, 4096, 0, 4096, i64::MIN, -8192],
        ] {
            let mut ids = queue.to_vec();
            ids.extend_from_slice(input);
            let n = unsafe { cloudy_queue_append_v1(ids.as_mut_ptr(), queue.len(), input.len()) };
            let expected = if input.len() == 6 {
                &[0, 2, 4][..]
            } else {
                &[0, 2, 4, 6, 10]
            };
            assert_eq!(n as usize, expected.len());
            assert_eq!(&ids[..queue.len()], &queue);
            assert_eq!(&ids[queue.len()..queue.len() + expected.len()], expected);
        }
    }

    // An empty request reads no buffer, and invalid ranges are rejected
    // before a writable slice is formed.
    #[test]
    fn rejects_invalid_ranges_before_writing() {
        let mut ids = [4i64, 8, 15];
        let ptr = ids.as_mut_ptr();
        unsafe {
            assert_eq!(cloudy_queue_append_v1(std::ptr::null_mut(), 5, 0), 0);
            assert_eq!(cloudy_queue_append_v1(std::ptr::null_mut(), 0, 1), -1);
            assert_eq!(cloudy_queue_append_v1(ptr, usize::MAX, 2), -1);
            assert_eq!(cloudy_queue_append_v1(ptr, 0, isize::MAX as usize), -1);
            assert_eq!(cloudy_queue_append_v1(ptr.byte_add(1), 1, 1), -1);
        }
        assert_eq!(ids, [4, 8, 15]);
    }
}
