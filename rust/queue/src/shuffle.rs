use std::{panic, slice};

/// Shuffles the existing catalog indices in place using one caller-supplied
/// seed, then puts the chosen entry first if present. Returns one on success.
///
/// # Safety
/// For nonzero count, order must point to count initialized, exclusively
/// writable machine words for the duration of this call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_queue_shuffle_v1(
    order: *mut isize,
    count: usize,
    first: isize,
    seed: u64,
) -> u8 {
    if count == 0 {
        return 1;
    }
    if order.is_null() || count > isize::MAX as usize / size_of::<isize>() {
        return 0;
    }
    // All writes are swaps, so the original entries survive even on failure.
    let shuffled = panic::catch_unwind(|| {
        let order = unsafe { slice::from_raw_parts_mut(order, count) };
        fastrand::Rng::with_seed(seed).shuffle(order);
        if let Some(i) = order.iter().position(|&entry| entry == first) {
            order.swap(0, i);
        }
    });
    u8::from(shuffled.is_ok())
}

#[cfg(test)]
mod tests {
    use super::cloudy_queue_shuffle_v1;

    // Shuffling operates on the supplied entries, including duplicates or a missing first track.
    #[test]
    fn shuffle_supplied_entries() {
        for first in [7, -99] {
            let original = [42, -1, 7, 0, 4, 4, 7, 12];
            let mut expected = original;
            expected.sort_unstable();
            let mut orders = std::collections::HashSet::new();
            for seed in 0..16 {
                let mut order = original;
                let ok = unsafe {
                    cloudy_queue_shuffle_v1(order.as_mut_ptr(), order.len(), first, seed)
                };
                assert_eq!(ok, 1);
                if original.contains(&first) {
                    assert_eq!(order[0], first);
                }
                orders.insert(order);
                order.sort_unstable();
                assert_eq!(order, expected);
            }
            assert!(orders.len() > 1);
        }
    }
}
