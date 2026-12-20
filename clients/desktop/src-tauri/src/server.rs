//! Remembers the connected server between launches (server.json in the
//! app's config directory).

use std::fs;

use serde::{Deserialize, Serialize};
use tauri::{AppHandle, Manager};
use url::Url;

const FILE: &str = "server.json";

#[derive(Serialize, Deserialize)]
struct Saved {
    url: String,
}

pub fn load(app: &AppHandle) -> Option<Url> {
    let path = app.path().app_config_dir().ok()?.join(FILE);
    let saved: Saved = serde_json::from_slice(&fs::read(path).ok()?).ok()?;
    crate::normalize(&saved.url)
}

pub fn save(app: &AppHandle, server: Option<&Url>) {
    let Ok(dir) = app.path().app_config_dir() else { return };
    let path = dir.join(FILE);
    let result = match server {
        Some(url) => fs::create_dir_all(&dir).and_then(|()| {
            let data = serde_json::to_vec(&Saved { url: url.origin().ascii_serialization() }).unwrap_or_default();
            fs::write(&path, data)
        }),
        None => match fs::remove_file(&path) {
            Err(err) if err.kind() == std::io::ErrorKind::NotFound => Ok(()),
            other => other,
        },
    };
    if let Err(err) = result {
        eprintln!("saving the server failed: {err}");
    }
}
