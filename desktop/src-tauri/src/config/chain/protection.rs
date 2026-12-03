use super::failure;
use anyhow::Result;

#[cfg(windows)]
const HEADER: &[u8] = b"CDP\x01";

#[cfg(not(windows))]
const HEADER_UNIX: &[u8] = b"CDP\x02";

#[cfg(windows)]
pub(crate) fn protect(plaintext: &[u8]) -> Result<Vec<u8>> {
    let output = win_dpapi::transform(plaintext, true)?;
    let mut encoded = HEADER.to_vec();
    encoded.extend(output);
    Ok(encoded)
}

#[cfg(windows)]
pub(crate) fn unprotect(encoded: &[u8]) -> Result<Vec<u8>> {
    let payload = encoded.strip_prefix(HEADER).ok_or_else(|| {
        failure(
            "CREDENTIAL_STORE_FAILED",
            "The protected credential format is not supported.",
        )
    })?;
    win_dpapi::transform(payload, false)
}

#[cfg(not(windows))]
pub(crate) fn protect(plaintext: &[u8]) -> Result<Vec<u8>> {
    unix_seal::seal(plaintext)
}

#[cfg(not(windows))]
pub(crate) fn unprotect(encoded: &[u8]) -> Result<Vec<u8>> {
    unix_seal::open(encoded)
}

#[cfg(windows)]
mod win_dpapi {
    use super::{Result, failure};
    use windows::{
        Win32::{
            Foundation::{HLOCAL, LocalFree},
            Security::Cryptography::{
                CRYPT_INTEGER_BLOB, CRYPTPROTECT_UI_FORBIDDEN, CryptProtectData, CryptUnprotectData,
            },
        },
        core::PCWSTR,
    };

    pub(super) fn transform(input: &[u8], encrypt: bool) -> Result<Vec<u8>> {
        let data = CRYPT_INTEGER_BLOB {
            cbData: u32::try_from(input.len())
                .map_err(|_| failure("CREDENTIAL_STORE_FAILED", "Protected data is too large."))?,
            pbData: input.as_ptr().cast_mut(),
        };
        let mut output = CRYPT_INTEGER_BLOB::default();
        let mut output = scopeguard::guard(&mut output, |output| {
            if !output.pbData.is_null() {
                unsafe {
                    let _ = LocalFree(Some(HLOCAL(output.pbData.cast())));
                }
            }
        });
        let result = unsafe {
            if encrypt {
                CryptProtectData(
                    &data,
                    PCWSTR::null(),
                    None,
                    None,
                    None,
                    CRYPTPROTECT_UI_FORBIDDEN,
                    &mut **output,
                )
            } else {
                CryptUnprotectData(&data, None, None, None, None, CRYPTPROTECT_UI_FORBIDDEN, &mut **output)
            }
        };
        result.map_err(|_| {
            failure(
                "CREDENTIAL_STORE_FAILED",
                "Windows could not protect or read credentials for this user. Re-enter credentials after moving to another computer or account.",
            )
        })?;
        Ok(unsafe { std::slice::from_raw_parts(output.pbData, output.cbData as usize) }.to_vec())
    }
}

#[cfg(not(windows))]
mod unix_seal {
    use super::{HEADER_UNIX, Result, failure};
    use aes_gcm::{
        Aes256Gcm, KeyInit as _, Nonce,
        aead::{Aead as _, Payload},
    };
    use sha2::{Digest as _, Sha256};
    use std::os::unix::fs::PermissionsExt as _;

    fn derive_user_key() -> Result<[u8; 32]> {
        let home = crate::utils::dirs::app_home_dir()
            .map_err(|_| failure("CREDENTIAL_STORE_FAILED", "Could not resolve private data directory."))?;
        std::fs::create_dir_all(&home)
            .map_err(|_| failure("CREDENTIAL_STORE_FAILED", "Could not create private data directory."))?;
        let key_file = home.join(".omni-cred-master.key");
        let raw_secret = if key_file.is_file() {
            std::fs::read(&key_file)
                .map_err(|_| failure("CREDENTIAL_STORE_FAILED", "Could not read local credential key."))?
        } else {
            let mut generated = [0_u8; 32];
            getrandom::fill(&mut generated)
                .map_err(|_| failure("CREDENTIAL_STORE_FAILED", "OS CSPRNG unavailable."))?;
            std::fs::write(&key_file, generated)
                .map_err(|_| failure("CREDENTIAL_STORE_FAILED", "Could not persist local credential key."))?;
            let _ = std::fs::set_permissions(&key_file, std::fs::Permissions::from_mode(0o600));
            generated.to_vec()
        };
        let uid = unsafe { libc::geteuid() };
        let host = gethostname::gethostname();
        let mut hasher = Sha256::new();
        hasher.update(b"OMNIPROXY_UNIX_CRED_V2:");
        hasher.update(uid.to_le_bytes());
        hasher.update(host.as_encoded_bytes());
        hasher.update(&raw_secret);
        let digest = hasher.finalize();
        let mut out = [0_u8; 32];
        out.copy_from_slice(&digest);
        Ok(out)
    }

    pub(super) fn seal(plaintext: &[u8]) -> Result<Vec<u8>> {
        let key = derive_user_key()?;
        let cipher = Aes256Gcm::new((&key).into());
        let mut nonce_bytes = [0_u8; 12];
        getrandom::fill(&mut nonce_bytes)
            .map_err(|_| failure("CREDENTIAL_STORE_FAILED", "OS CSPRNG unavailable."))?;
        let ciphertext = cipher
            .encrypt(
                Nonce::from_slice(&nonce_bytes),
                Payload {
                    msg: plaintext,
                    aad: HEADER_UNIX,
                },
            )
            .map_err(|_| failure("CREDENTIAL_STORE_FAILED", "Credential encryption failed."))?;
        let mut out = Vec::with_capacity(HEADER_UNIX.len() + 12 + ciphertext.len());
        out.extend_from_slice(HEADER_UNIX);
        out.extend_from_slice(&nonce_bytes);
        out.extend_from_slice(&ciphertext);
        Ok(out)
    }

    pub(super) fn open(encoded: &[u8]) -> Result<Vec<u8>> {
        let body = encoded.strip_prefix(HEADER_UNIX).ok_or_else(|| {
            failure(
                "CREDENTIAL_STORE_FAILED",
                "The protected credential format is not supported.",
            )
        })?;
        if body.len() < 12 + 16 {
            return Err(failure("CREDENTIAL_STORE_FAILED", "Protected credential data is truncated."));
        }
        let (nonce_bytes, ciphertext) = body.split_at(12);
        let key = derive_user_key()?;
        let cipher = Aes256Gcm::new((&key).into());
        cipher
            .decrypt(
                Nonce::from_slice(nonce_bytes),
                Payload {
                    msg: ciphertext,
                    aad: HEADER_UNIX,
                },
            )
            .map_err(|_| failure("CREDENTIAL_STORE_FAILED", "Credential authentication failed."))
    }
}

#[cfg(test)]
mod tests {
    use super::{protect, unprotect};

    #[test]
    fn dpapi_roundtrip_requires_an_intact_blob_and_version() -> anyhow::Result<()> {
        let secret = "temporary-user:密碼&:\"".as_bytes();
        let encoded = protect(secret)?;
        assert!(!encoded.windows(secret.len()).any(|window| window == secret));
        assert_eq!(unprotect(&encoded)?, secret);
        let mut tampered = encoded;
        if let Some(last) = tampered.last_mut() {
            *last ^= 1;
        }
        assert!(unprotect(&tampered).is_err());
        assert!(unprotect(b"unknown").is_err());
        Ok(())
    }
}
