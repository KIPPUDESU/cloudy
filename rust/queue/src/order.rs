use std::{panic, slice};

/// Checks that the saved or shared order contains each catalog index once.
/// Returns 1 for a permutation, 0 for invalid data and 2 on failure.
///
/// # Safety
/// For a nonempty order, `order` must point to `count` readable machine words.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_queue_valid_order_v1(order: *const usize, count: usize) -> u8 {
    if count == 0 {
        return 1;
    }
    if order.is_null() || count > isize::MAX as usize / size_of::<usize>() {
        return 2;
    }
    panic::catch_unwind(|| {
        let order = unsafe { slice::from_raw_parts(order, count) };
        let mut seen = vec![0_u64; count.div_ceil(64)];
        for &index in order {
            if index >= count {
                return 0;
            }
            let word = &mut seen[index / 64];
            let bit = 1 << (index % 64);
            if *word & bit != 0 {
                return 0;
            }
            *word |= bit;
        }
        1
    })
    .unwrap_or(2)
}
