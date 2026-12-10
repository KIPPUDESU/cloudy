use crate::align::{Row, align};
use std::{panic, slice};

#[repr(C)]
#[derive(Clone, Copy)]
pub struct Sources {
    translation: isize,
    roman: isize,
}

fn plan(
    rows: &[Row],
    flags: &[u8],
    to: usize,
    translations: bool,
    out: &mut [Sources],
) -> Option<()> {
    if flags.iter().any(|flag| flag & !3 != 0) {
        return None;
    }
    let (target, source) = rows.split_at(to);
    let (existing, supplied) = flags.split_at(to);
    let replace = translations && supplied.iter().any(|f| f & 1 != 0);
    let mut pairs = vec![-1; source.len()];
    align(target, source, &mut pairs)?;
    out.fill(Sources {
        translation: if replace { -2 } else { -1 },
        roman: -1,
    });
    for (i, &dest) in pairs.iter().enumerate() {
        if dest < 0 {
            continue;
        }
        let j = dest as usize;
        if replace && supplied[i] & 1 != 0 {
            out[j].translation = i as isize;
        }
        if existing[j] & 2 == 0 && supplied[i] & 2 != 0 {
            out[j].roman = i as isize;
        }
    }
    Some(())
}

/// Select translated and romanized text from another version of the song.
/// Each output describes a target line; nonnegative values select a source
/// line, -1 keeps the field, and -2 clears a replaced translation.
///
/// # Safety
/// rows and flags must be readable for the combined counts (targets first).
/// out must be separate writable, initialized storage for to Sources. Keep the buffers
/// alive and aligned for the duration of the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_keep_v1(
    rows: *const Row,
    flags: *const u8,
    to: usize,
    from: usize,
    translations: u8,
    out: *mut Sources,
) -> u8 {
    let Some(total) = to.checked_add(from) else {
        return 0;
    };
    if translations > 1
        || total > isize::MAX as usize / size_of::<Row>()
        || to > isize::MAX as usize / size_of::<Sources>()
    {
        return 0;
    }
    if to == 0 {
        return 1;
    }
    if rows.is_null() || !rows.is_aligned() || flags.is_null() || out.is_null() || !out.is_aligned()
    {
        return 0;
    }
    let Some(rows_end) = rows.addr().checked_add(total * size_of::<Row>()) else {
        return 0;
    };
    let Some(flags_end) = flags.addr().checked_add(total) else {
        return 0;
    };
    let Some(out_end) = out.addr().checked_add(to * size_of::<Sources>()) else {
        return 0;
    };
    if (rows.addr() < out_end && out.addr() < rows_end)
        || (flags.addr() < out_end && out.addr() < flags_end)
    {
        return 0;
    }
    u8::from(matches!(
        panic::catch_unwind(|| {
            plan(
                unsafe { slice::from_raw_parts(rows, total) },
                unsafe { slice::from_raw_parts(flags, total) },
                to,
                translations != 0,
                unsafe { slice::from_raw_parts_mut(out, to) },
            )
        }),
        Ok(Some(()))
    ))
}
