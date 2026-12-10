use std::{panic, slice};

// Equal keys are the same normalized words across both sources. Go normalizes
// with its Unicode tables, and reserves zero for a line without comparable text.
#[repr(C)]
pub struct Row {
    pub(crate) at: i64,
    pub(crate) key: usize,
}

#[derive(Default)]
struct Group {
    targets: Vec<usize>,
    source_count: usize,
}

fn closest(
    to: &[Row],
    candidates: impl Iterator<Item = usize>,
    taken: &[bool],
    at: i64,
    reach: i64,
) -> Option<usize> {
    let mut best = None;
    let mut distance = reach;
    for j in candidates {
        let gap = to[j].at.wrapping_sub(at).wrapping_abs();
        if !taken[j] && gap < distance {
            best = Some(j);
            distance = gap;
        }
    }
    best
}

pub(crate) fn align(to: &[Row], from: &[Row], pair: &mut [isize]) -> Option<(isize, isize)> {
    let max_key = to.iter().chain(from).map(|row| row.key).max().unwrap_or(0);
    if max_key > to.len() + from.len() {
        return None;
    }
    let mut groups: Vec<Group> = (0..=max_key).map(|_| Group::default()).collect();
    for (j, row) in to.iter().enumerate() {
        groups[row.key].targets.push(j);
    }
    for row in from {
        groups[row.key].source_count += 1;
    }

    // The median time difference of the lyrics that occur once on both sides.
    let mut gaps = Vec::new();
    for row in from {
        let group = &groups[row.key];
        if row.key != 0 && group.source_count == 1 && group.targets.len() == 1 {
            gaps.push(to[group.targets[0]].at.wrapping_sub(row.at));
        }
    }
    let offset = if gaps.is_empty() {
        0
    } else {
        let mid = gaps.len() / 2;
        *gaps.select_nth_unstable(mid).1
    };

    // Reserve identical words first so a time-only match cannot take them.
    pair.fill(-1);
    let mut taken = vec![false; to.len()];
    let (mut matched, mut worded) = (0, 0);
    for (i, row) in from.iter().enumerate() {
        if row.key == 0 {
            continue;
        }
        worded += 1;
        let candidates = groups[row.key].targets.iter().copied();
        if let Some(j) = closest(
            to,
            candidates,
            &taken,
            row.at.wrapping_add(offset),
            5_000_000_000,
        ) {
            pair[i] = j as isize;
            taken[j] = true;
            matched += 1;
        }
    }
    for (i, row) in from.iter().enumerate() {
        if pair[i] >= 0 {
            continue;
        }
        if let Some(j) = closest(
            to,
            0..to.len(),
            &taken,
            row.at.wrapping_add(offset),
            1_500_000_000,
        ) {
            pair[i] = j as isize;
            taken[j] = true;
        }
    }
    Some((matched, worded))
}

/// Pairs two sets of lyric lines. The first two output integers count source
/// lines paired by text and source lines with text. The rest are target
/// indices in source order (-1 for unmatched). Returns one on success.
///
/// # Safety
/// rows must be readable for to_len + from_len aligned Row values, targets
/// first. It may be null if both counts are zero. out must point to separate,
/// writable storage for 2 + from_len aligned isize values, valid for this call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_align_v1(
    rows: *const Row,
    to_len: usize,
    from_len: usize,
    out: *mut isize,
) -> u8 {
    let Some(n) = to_len.checked_add(from_len) else {
        return 0;
    };
    if out.is_null() || n > isize::MAX as usize / size_of::<Row>() || (n != 0 && rows.is_null()) {
        return 0;
    }
    let result = panic::catch_unwind(|| {
        let rows = if n == 0 {
            &[]
        } else {
            unsafe { slice::from_raw_parts(rows, n) }
        };
        let out = unsafe { slice::from_raw_parts_mut(out, 2 + from_len) };
        let (to, from) = rows.split_at(to_len);
        let (matched, worded) = align(to, from, &mut out[2..])?;
        out[0] = matched;
        out[1] = worded;
        Some(())
    });
    u8::from(matches!(result, Ok(Some(()))))
}
