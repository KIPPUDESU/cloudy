use std::{
    collections::{HashMap, hash_map::Entry},
    slice,
};

use crate::byte_range;

/// Maps each discovered path to its last indexed row, or -1 for a new file
/// and -2 for a repeated discovery. Keys are normalized by the host and
/// packed as indexed paths followed by discovered paths. Each end offset is
/// exclusive. Returns zero without changing output when the plan is invalid.
///
/// # Safety
/// Nonempty inputs must be readable for the stated lengths and output must
/// hold found_count writable machine words. Keep the allocations alive and
/// do not modify the inputs or access output during the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_library_scan_paths_v1(
    ends: *const usize,
    indexed_count: usize,
    found_count: usize,
    keys: *const u8,
    keys_len: usize,
    output: *mut isize,
) -> u32 {
    let Some(total) = indexed_count.checked_add(found_count) else {
        return 0;
    };
    if total == 0 {
        return u32::from(keys_len == 0);
    }
    let (Some(offsets), Some(bytes), Some(out)) = (
        byte_range(ends, total),
        byte_range(keys, keys_len),
        byte_range(output.cast_const(), found_count),
    ) else {
        return 0;
    };
    if [offsets, bytes]
        .iter()
        .any(|input| input.start < out.end && out.start < input.end)
    {
        return 0;
    }
    let ends = unsafe { slice::from_raw_parts(ends, total) };
    if ends.last() != Some(&keys_len) || !ends.is_sorted() {
        return 0;
    }
    if found_count == 0 {
        return 1;
    }
    let keys = if keys_len == 0 {
        &[]
    } else {
        unsafe { slice::from_raw_parts(keys, keys_len) }
    };
    let key = |i: usize| {
        let start = if i == 0 { 0 } else { ends[i - 1] };
        &keys[start..ends[i]]
    };

    // Map to the first discovered row, so overlapping folders keep their
    // traversal order. Later index entries overwrite earlier matches there.
    let mut found = HashMap::new();
    if found.try_reserve(found_count).is_err() {
        return 0;
    }
    for i in 0..found_count {
        let value = match found.entry(key(indexed_count + i)) {
            Entry::Vacant(slot) => {
                slot.insert(i);
                -1
            }
            Entry::Occupied(_) => -2,
        };
        unsafe { output.add(i).write(value) };
    }
    for i in 0..indexed_count {
        if let Some(&dest) = found.get(key(i)) {
            unsafe { output.add(dest).write(i as isize) };
        }
    }
    1
}

#[repr(C)]
#[derive(Clone, Copy)]
pub struct ScanStampPair {
    old_size: i64,
    new_size: i64,
    old_seconds: i64,
    new_seconds: i64,
    old_nanos: u32,
    new_nanos: u32,
    flags: u32, // Numbered, keyed, grouped from low to high.
}

/// Writes one byte per candidate, 1 if the complete indexed row can be reused.
/// Invalid buffers or timestamps return zero without changing output.
///
/// # Safety
/// Rows must be readable and output must be writable for count entries.
/// Keep those allocations alive and do not modify the input or access the
/// output during the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_library_scan_reuse_v1(
    rows: *const ScanStampPair,
    count: usize,
    output: *mut u8,
) -> u32 {
    if count == 0 {
        return 1;
    }
    let (Some(input), Some(out)) = (
        byte_range(rows, count),
        byte_range(output.cast_const(), count),
    ) else {
        return 0;
    };
    if input.start < out.end && out.start < input.end {
        return 0;
    }
    let rows = unsafe { slice::from_raw_parts(rows, count) };
    if rows
        .iter()
        .any(|row| row.old_nanos >= 1_000_000_000 || row.new_nanos >= 1_000_000_000)
    {
        return 0;
    }
    for (i, row) in rows.iter().enumerate() {
        let reuse = row.flags == 7
            && row.old_size == row.new_size
            && row.old_seconds == row.new_seconds
            && row.old_nanos == row.new_nanos;
        unsafe { output.add(i).write(u8::from(reuse)) };
    }
    1
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::ptr;

    // Discovery keeps its first occurrence, but the last cached row wins even for raw path bytes.
    #[test]
    fn matches_raw_keys_and_marks_discovery_duplicates() {
        let keys: &[&[u8]] = &[
            b"x", b"", b"x", b"y", b"x", b"z", b"", b"x", b"z", b"\xff", b"X", b"x\0",
        ];
        let mut bytes = Vec::new();
        let ends: Vec<_> = keys
            .iter()
            .map(|key| {
                bytes.extend_from_slice(key);
                bytes.len()
            })
            .collect();
        let mut out = [97; 8];
        let ok = unsafe {
            cloudy_library_scan_paths_v1(
                ends.as_ptr(),
                4,
                out.len(),
                bytes.as_ptr(),
                bytes.len(),
                out.as_mut_ptr(),
            )
        };
        assert_eq!(ok, 1);
        assert_eq!(out, [2, -1, 1, -2, -2, -1, -1, -1]);
    }

    // Empty scans and empty path keys do not need backing byte storage.
    #[test]
    fn scans_empty_keys_and_missing_sides() {
        for (indexed, found, expected) in [
            (0, 0, &[][..]),
            (2, 0, &[]),
            (0, 3, &[-1, -2, -2]),
            (2, 1, &[1]),
        ] {
            let ends = vec![0; indexed + found];
            let mut out = vec![97; found];
            let ok = unsafe {
                cloudy_library_scan_paths_v1(
                    if ends.is_empty() {
                        ptr::null()
                    } else {
                        ends.as_ptr()
                    },
                    indexed,
                    found,
                    ptr::null(),
                    0,
                    if out.is_empty() {
                        ptr::null_mut()
                    } else {
                        out.as_mut_ptr()
                    },
                )
            };
            assert_eq!(ok, 1);
            assert_eq!(out, expected);
        }
    }

    // A malformed offset or an invalid buffer leaves the whole path plan untouched.
    #[test]
    fn rejects_bad_scan_paths_before_writing() {
        let keys = b"abc";
        let mut out = [97isize; 2];
        for ends in [[1, 3, 2], [1, 0, 3], [1, 2, 4]] {
            let status = unsafe {
                cloudy_library_scan_paths_v1(
                    ends.as_ptr(),
                    1,
                    2,
                    keys.as_ptr(),
                    keys.len(),
                    out.as_mut_ptr(),
                )
            };
            assert_eq!(status, 0);
            assert_eq!(out, [97; 2]);
        }
        let ends = [1, 2, 3];
        let e = ends.as_ptr();
        let k = keys.as_ptr();
        let o = out.as_mut_ptr();
        for (ep, n, m, kp, len, op) in [
            (ptr::null(), 1, 2, k, 3, o),
            (e, usize::MAX, 2, k, 3, o),
            (e, 1, 2, ptr::null(), 3, o),
            (e, 1, 2, k, usize::MAX, o),
            (e, 1, 2, k, 3, ptr::null_mut()),
            (e, 1, 2, k, 3, e.cast_mut().cast()),
            (e, 1, 2, o.cast_const().cast(), 3, o),
            (e.cast::<u8>().wrapping_add(1).cast(), 1, 2, k, 3, o),
        ] {
            assert_eq!(
                unsafe { cloudy_library_scan_paths_v1(ep, n, m, kp, len, op) },
                0
            );
            assert_eq!(out, [97; 2]);
        }
    }

    const STAMP: ScanStampPair = ScanStampPair {
        old_size: 17,
        new_size: 17,
        old_seconds: i64::MIN,
        new_seconds: i64::MIN,
        old_nanos: 999_999_999,
        new_nanos: 999_999_999,
        flags: 7,
    };

    // Every metadata flag, size, and both parts of the timestamp govern reuse independently.
    #[test]
    fn reuses_only_complete_and_unchanged_rows() {
        let rows = [
            STAMP,
            ScanStampPair {
                new_size: 18,
                ..STAMP
            },
            ScanStampPair {
                new_seconds: i64::MAX,
                ..STAMP
            },
            ScanStampPair {
                new_nanos: 999_999_998,
                ..STAMP
            },
            ScanStampPair { flags: 3, ..STAMP },
            ScanStampPair { flags: 5, ..STAMP },
            ScanStampPair { flags: 6, ..STAMP },
            ScanStampPair { flags: 15, ..STAMP },
        ];
        let mut out = [97u8; 8];
        assert_eq!(
            unsafe { cloudy_library_scan_reuse_v1(rows.as_ptr(), rows.len(), out.as_mut_ptr()) },
            1
        );
        assert_eq!(out, [1, 0, 0, 0, 0, 0, 0, 0]);
        assert_eq!(
            unsafe { cloudy_library_scan_reuse_v1(ptr::null(), 0, ptr::null_mut()) },
            1
        );
    }

    // A malformed stamp or output buffer cannot leave the front of a batch marked reusable.
    #[test]
    fn rejects_bad_stamps_before_writing() {
        let mut out = [97u8; 2];
        let o = out.as_mut_ptr();
        for broken in [
            ScanStampPair {
                old_nanos: 1_000_000_000,
                ..STAMP
            },
            ScanStampPair {
                new_nanos: 1_000_000_000,
                ..STAMP
            },
        ] {
            let rows = [STAMP, broken];
            assert_eq!(
                unsafe { cloudy_library_scan_reuse_v1(rows.as_ptr(), 2, o) },
                0
            );
            assert_eq!(out, [97; 2]);
        }
        let rows = [STAMP, STAMP];
        let r = rows.as_ptr();
        for (rp, n, op) in [
            (ptr::null(), 2, o),
            (r, 2, ptr::null_mut()),
            (r, 2, r.cast_mut().cast()),
            (r, usize::MAX, o),
            (r.cast::<u8>().wrapping_add(1).cast(), 2, o),
        ] {
            assert_eq!(unsafe { cloudy_library_scan_reuse_v1(rp, n, op) }, 0);
            assert_eq!(out, [97; 2]);
        }
    }
}
