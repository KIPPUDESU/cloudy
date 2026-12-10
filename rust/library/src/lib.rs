mod local_lyrics;
mod matching;
mod scan;
mod tags;

use std::{ops::Range, slice};

#[repr(C)]
pub struct Row {
    seconds: i64,
    nanos: u64,
    end: usize, // Exclusive end of the path in the shared byte buffer.
}

// The caller supplies the storage. Check its size and address range before
// constructing a slice or testing whether two buffers overlap.
fn byte_range<T>(ptr: *const T, count: usize) -> Option<Range<usize>> {
    if count == 0 {
        return Some(0..0);
    }
    let bytes = count.checked_mul(size_of::<T>())?;
    if ptr.is_null() || !ptr.is_aligned() || bytes > isize::MAX as usize {
        return None;
    }
    Some(ptr.addr()..ptr.addr().checked_add(bytes)?)
}

/// Orders a library newest first, then by path bytes and then original position.
/// On success, order[destination] is the source index. Invalid input returns
/// zero without changing order.
///
/// # Safety
/// Nonempty inputs must be readable for the stated lengths. Order must hold
/// count writable machine words. Keep those allocations alive and do not
/// modify the inputs or access the output during the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_library_sort_v1(
    rows: *const Row,
    count: usize,
    paths: *const u8,
    path_bytes: usize,
    order: *mut usize,
) -> u32 {
    if count == 0 {
        return u32::from(path_bytes == 0);
    }
    let (Some(keys), Some(names), Some(output)) = (
        byte_range(rows, count),
        byte_range(paths, path_bytes),
        byte_range(order.cast_const(), count),
    ) else {
        return 0;
    };
    if [keys, names]
        .iter()
        .any(|input| input.start < output.end && output.start < input.end)
    {
        return 0;
    }

    let rows = unsafe { slice::from_raw_parts(rows, count) };
    let mut start = 0;
    for row in rows {
        if row.nanos >= 1_000_000_000 || row.end < start || row.end > path_bytes {
            return 0;
        }
        start = row.end;
    }
    if start != path_bytes {
        return 0;
    }
    let paths = if path_bytes == 0 {
        &[]
    } else {
        unsafe { slice::from_raw_parts(paths, path_bytes) }
    };
    let path = |i: usize| {
        let start = if i == 0 { 0 } else { rows[i - 1].end };
        &paths[start..rows[i].end]
    };
    for i in 0..count {
        unsafe { order.add(i).write(i) };
    }
    let order = unsafe { slice::from_raw_parts_mut(order, count) };
    order.sort_unstable_by(|&a, &b| {
        rows[b]
            .seconds
            .cmp(&rows[a].seconds)
            .then_with(|| rows[b].nanos.cmp(&rows[a].nanos))
            .then_with(|| path(a).cmp(path(b)))
            .then_with(|| a.cmp(&b))
    });
    1
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::ptr;

    // The entire timestamp takes precedence over the path, and identical
    // keys retain their positions even when the path is not UTF-8.
    #[test]
    fn orders_by_timestamp_then_raw_path_stably() {
        let keys: &[(i64, u64, &[u8])] = &[
            (i64::MIN, 999_999_999, b"z"),
            (0, 17, b"\xff"),
            (0, 17, b"\0"),
            (0, 17, b"\0"),
            (i64::MAX, 0, b"\xff"),
            (0, 18, b"p"),
            (0, 17, b""),
            (0, 17, b"a\0"),
            (0, 17, b"a"),
            (-1, 0, b""),
        ];
        let mut paths = Vec::new();
        let rows: Vec<_> = keys
            .iter()
            .map(|&(seconds, nanos, path)| {
                paths.extend_from_slice(path);
                Row {
                    seconds,
                    nanos,
                    end: paths.len(),
                }
            })
            .collect();
        let mut order = vec![usize::MAX; keys.len()];
        let status = unsafe {
            cloudy_library_sort_v1(
                rows.as_ptr(),
                rows.len(),
                paths.as_ptr(),
                paths.len(),
                order.as_mut_ptr(),
            )
        };
        assert_eq!(status, 1);
        assert_eq!(order, [4, 5, 6, 2, 3, 8, 7, 1, 9, 0]);
    }

    // Empty paths need no backing buffer, including for multiple records.
    #[test]
    fn accepts_empty_paths_and_empty_library() {
        let rows = [
            Row {
                seconds: -1,
                nanos: 0,
                end: 0,
            },
            Row {
                seconds: 1,
                nanos: 0,
                end: 0,
            },
        ];
        let mut order = [usize::MAX; 2];
        assert_eq!(
            unsafe { cloudy_library_sort_v1(rows.as_ptr(), 2, ptr::null(), 0, order.as_mut_ptr()) },
            1
        );
        assert_eq!(order, [1, 0]);
        assert_eq!(
            unsafe { cloudy_library_sort_v1(ptr::null(), 0, ptr::null(), 0, ptr::null_mut()) },
            1
        );
    }

    // Even a malformed final row rejects the entire plan before writing.
    #[test]
    fn rejects_invalid_rows_without_overwriting_order() {
        let paths = b"abc";
        for (end, nanos) in [(1, 0), (2, 0), (4, 0), (3, 1_000_000_000)] {
            let rows = [
                Row {
                    seconds: 1,
                    nanos: 0,
                    end: 2,
                },
                Row {
                    seconds: 0,
                    nanos,
                    end,
                },
            ];
            let mut order = [97, 89];
            assert_eq!(
                unsafe {
                    cloudy_library_sort_v1(
                        rows.as_ptr(),
                        rows.len(),
                        paths.as_ptr(),
                        paths.len(),
                        order.as_mut_ptr(),
                    )
                },
                0
            );
            assert_eq!(order, [97, 89]);
        }
    }

    // Invalid address ranges and overlapping output are rejected before use.
    #[test]
    fn rejects_null_misaligned_overlapping_and_oversized_buffers() {
        let row = Row {
            seconds: 0,
            nanos: 0,
            end: 1,
        };
        let rows = &row as *const Row;
        let path = b"a".as_ptr();
        let mut word = 97usize;
        let out = &mut word as *mut usize;
        for (rows, n, path, size, order) in [
            (ptr::null(), 1, path, 1, out),
            (rows, 1, ptr::null(), 1, out),
            (rows, 1, path, 1, ptr::null_mut()),
            (rows.cast::<u8>().wrapping_add(1).cast(), 1, path, 1, out),
            (rows, 1, path, 1, out.cast::<u8>().wrapping_add(1).cast()),
            (rows, 1, path, 1, rows.cast_mut().cast()),
            (rows, 1, out.cast_const().cast(), 1, out),
            (rows, usize::MAX, path, 1, out),
            (rows, 1, path, usize::MAX, out),
        ] {
            assert_eq!(
                unsafe { cloudy_library_sort_v1(rows, n, path, size, order) },
                0
            );
            assert_eq!(word, 97);
        }
    }
}
