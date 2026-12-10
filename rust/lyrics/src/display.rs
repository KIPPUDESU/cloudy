use crate::align::{self, Row};
use std::{panic, slice};

#[repr(C)]
pub struct DisplayRow {
    end: i64,
    note: isize,
}

const PLAIN: usize = 0;
const ROMAN: usize = 2;
const REACH: i64 = 1_500_000_000;

struct Timeline<'a> {
    rows: &'a [Row],
    sorted: bool,
}

impl<'a> Timeline<'a> {
    fn new(rows: &'a [Row]) -> Self {
        Self {
            rows,
            sorted: rows.windows(2).all(|p| p[0].at <= p[1].at),
        }
    }

    fn nearest(&self, at: i64) -> Option<usize> {
        let first = self.rows.first()?;
        let last = self.rows.last()?;
        // Build produces sorted rows. AddRoman also accepts external, unsorted
        // lines. For extreme clocks reproduce Go's signed duration arithmetic.
        if !self.sorted
            || first.at.abs_diff(at) > i64::MAX as u64
            || last.at.abs_diff(at) > i64::MAX as u64
        {
            return self
                .rows
                .iter()
                .enumerate()
                .map(|(i, r)| (r.at.wrapping_sub(at).wrapping_abs(), i))
                .filter(|&(gap, _)| gap < REACH)
                .min()
                .map(|(_, i)| i);
        }
        let next = self.rows.partition_point(|r| r.at < at);
        let mut best = None;
        let mut gap = REACH;
        if next > 0 {
            let previous_time = self.rows[next - 1].at;
            let distance = at - previous_time;
            if distance < gap {
                gap = distance;
                // nearest() chooses the first original row when timestamps tie.
                let mut i = next - 1;
                if i > 0 && self.rows[i - 1].at == previous_time {
                    i = self.rows[..i].partition_point(|r| r.at < previous_time);
                }
                best = Some(i);
            }
        }
        if next < self.rows.len() && self.rows[next].at - at < gap {
            Some(next)
        } else {
            best
        }
    }

    fn matches<'b>(&'b self, notes: &'b [Row]) -> impl Iterator<Item = (usize, usize)> + 'b {
        notes
            .iter()
            .enumerate()
            .filter(|(_, n)| n.key != 0)
            .filter_map(|(k, n)| Some((k, self.nearest(n.at)?)))
    }
}

fn plan(
    target: &[Row],
    base: &[Row],
    notes: &[Row],
    mode: usize,
    out: &mut [DisplayRow],
) -> Option<()> {
    for (i, r) in target.iter().enumerate() {
        let mut end = r.at.wrapping_add(6_000_000_000);
        if let Some(next) = target.get(i + 1) {
            end = end.min(next.at)
        }
        out[i] = DisplayRow {
            end: if mode == PLAIN { end } else { 0 },
            note: -1,
        };
    }
    if notes.is_empty() || target.is_empty() {
        return Some(());
    }
    let timeline = Timeline::new(target);
    let mut assigned = 0;
    for (k, i) in timeline.matches(notes) {
        if out[i].note < 0 && (mode != ROMAN || target[i].key == 0) {
            out[i].note = k as isize;
            assigned += 1;
        }
    }
    if base.is_empty() || assigned == notes.len() || assigned == target.len() {
        return Some(());
    }
    // LRC times may track the translations while the corresponding YRC words
    // begin elsewhere. Reserve the first nearby note at each LRC time even
    // when it was used by a direct match, matching the original tie rules.
    let mut of = vec![None; base.len()];
    for (k, i) in Timeline::new(base).matches(notes) {
        of[i].get_or_insert(k);
    }
    let mut pair = vec![-1; base.len()];
    align::align(target, base, &mut pair)?;
    let mut used = vec![false; notes.len()];
    for row in out.iter().filter(|r| r.note >= 0) {
        used[row.note as usize] = true;
    }
    for (j, k) in pair.into_iter().zip(of) {
        if let (Ok(j), Some(k)) = (usize::try_from(j), k) {
            if !used[k] && out[j].note < 0 {
                out[j].note = k as isize;
                used[k] = true;
            }
        }
    }
    Some(())
}

/// Plans the end of each ordinary display line and the source annotation
/// to attach. Rows are targets, ordinary LRC rows used for offset recovery,
/// then annotation rows. The latter have a nonzero key only for nonempty text.
/// In romanization mode there is no base and target keys mark occupied rows.
///
/// # Safety
/// rows must be readable for all three counts; out must have writable,
/// initialized storage for target_len DisplayRows. The buffers must be live
/// for this call. No references are retained after returning.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_display_v1(
    rows: *const Row,
    target_len: usize,
    base_len: usize,
    note_len: usize,
    mode: usize,
    out: *mut DisplayRow,
) -> u8 {
    let Some(count) = target_len
        .checked_add(base_len)
        .and_then(|n| n.checked_add(note_len))
    else {
        return 0;
    };
    if mode > ROMAN
        || (mode == ROMAN && base_len != 0)
        || count > isize::MAX as usize / size_of::<Row>()
        || target_len > isize::MAX as usize / size_of::<DisplayRow>()
        || count > 0 && (rows.is_null() || !rows.is_aligned())
        || target_len > 0 && (out.is_null() || !out.is_aligned())
    {
        return 0;
    }
    if target_len == 0 {
        return 1;
    }
    let Some(rows_end) = rows.addr().checked_add(count * size_of::<Row>()) else {
        return 0;
    };
    let Some(out_end) = out.addr().checked_add(target_len * size_of::<DisplayRow>()) else {
        return 0;
    };
    if rows.addr() < out_end && out.addr() < rows_end {
        return 0;
    }
    let result = panic::catch_unwind(|| {
        let rows = unsafe { slice::from_raw_parts(rows, count) };
        let out = unsafe { slice::from_raw_parts_mut(out, target_len) };
        let (target, rest) = rows.split_at(target_len);
        let (base, notes) = rest.split_at(base_len);
        plan(target, base, notes, mode, out)
    });
    u8::from(matches!(result, Ok(Some(()))))
}

#[cfg(test)]
mod tests {
    use super::*;

    // Equal distances prefer the first input row. The 1.5s limit is open,
    // including when user-supplied row times wrap Go's signed duration.
    #[test]
    fn nearest_preserves_order_cutoff_and_wrapping() {
        let queries = [
            i64::MIN,
            i64::MAX,
            -2 * REACH,
            -REACH,
            -1,
            0,
            1,
            REACH,
            2 * REACH,
        ];
        for times in [
            vec![],
            vec![0],
            vec![-1, -1, 1, 1],
            vec![1, -1, 1, -1],
            vec![i64::MIN, -1, 0, 1, i64::MAX],
            vec![i64::MAX, i64::MIN, -1, 0, 1],
        ] {
            let rows: Vec<_> = times.iter().map(|&at| Row { at, key: 0 }).collect();
            let timeline = Timeline::new(&rows);
            for at in queries {
                let mut expected = None;
                let mut best = REACH;
                for (i, t) in times.iter().enumerate() {
                    let distance = t.wrapping_sub(at).wrapping_abs();
                    if distance < best {
                        best = distance;
                        expected = Some(i);
                    }
                }
                assert_eq!(timeline.nearest(at), expected, "{times:?} at {at}");
            }
        }
    }
}
