use std::{fs, fs::OpenOptions, io::Write, path::Path, slice};

/// Write a private file beside its destination and rename it into place.
/// Returns 1 on success and 0 on any invalid input or filesystem failure.
/// The caller keeps both byte buffers alive for the duration of the call.
///
/// # Safety
/// `path` and `data` must point to readable buffers of the declared lengths.
/// The buffers must remain valid for the duration of the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_storage_write_atomic_v1(
    path: *const u8,
    path_len: usize,
    data: *const u8,
    data_len: usize,
    mode: u32,
) -> u32 {
    if path_len == 0 || path_len > isize::MAX as usize || data_len > isize::MAX as usize {
        return 0;
    }
    if path.is_null() || (data_len != 0 && data.is_null()) {
        return 0;
    }
    let path_bytes = unsafe { slice::from_raw_parts(path, path_len) };
    let Ok(path_str) = std::str::from_utf8(path_bytes) else {
        return 0;
    };
    let destination = Path::new(path_str);
    let parent = destination.parent().unwrap_or_else(|| Path::new("."));
    if fs::create_dir_all(parent).is_err() {
        return 0;
    }
    let part_string = format!("{path_str}.part");
    let part = Path::new(&part_string);
    let payload = unsafe { slice::from_raw_parts(data, data_len) };
    let result = (|| {
        let mut file = OpenOptions::new()
            .create(true)
            .truncate(true)
            .write(true)
            .open(part)?;
        file.write_all(payload)?;
        file.sync_all()?;
        #[cfg(unix)]
        file.set_permissions(fs::Permissions::from_mode(mode & 0o777))?;
        drop(file);
        fs::rename(part, destination)?;
        Ok::<(), std::io::Error>(())
    })();
    if result.is_err() {
        let _ = fs::remove_file(part);
        return 0;
    }
    1
}

#[cfg(unix)]
use std::os::unix::fs::PermissionsExt;

#[cfg(test)]
mod tests {
    use super::cloudy_storage_write_atomic_v1;
    use std::fs;

    #[test]
    fn writes_and_replaces_atomically() {
        let dir = tempfile_dir();
        let path = dir.join("state.json");
        fs::write(&path, b"old").unwrap();
        let path_bytes = path.to_str().unwrap().as_bytes();
        let ok = unsafe {
            cloudy_storage_write_atomic_v1(
                path_bytes.as_ptr(),
                path_bytes.len(),
                b"new".as_ptr(),
                3,
                0o600,
            )
        };
        assert_eq!(ok, 1);
        assert_eq!(fs::read(&path).unwrap(), b"new");
        assert!(!path.with_extension("json.part").exists());
        let _ = fs::remove_dir_all(dir);
    }

    fn tempfile_dir() -> std::path::PathBuf {
        let dir = std::env::temp_dir().join(format!("cloudy-storage-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        dir
    }
}
