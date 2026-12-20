//! Global hotkeys for push-to-talk, mute and deafen.
//!
//! Instead of registering system-wide shortcuts (which swallow the key in
//! other programs and cannot report key releases), a background thread polls
//! the state of at most three bound keys or mouse buttons while the web app
//! asks for them, that is while a voice channel or call is active. Changes
//! are sent to the page over a Tauri channel.

#[cfg(target_os = "linux")]
#[path = "linux.rs"]
mod platform;
#[cfg(target_os = "macos")]
#[path = "macos.rs"]
mod platform;
#[cfg(not(any(windows, target_os = "macos", target_os = "linux")))]
#[path = "unsupported.rs"]
mod platform;
#[cfg(windows)]
#[path = "windows.rs"]
mod platform;

use std::sync::{Arc, Condvar, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use serde::{Deserialize, Serialize};

const POLL_INTERVAL: Duration = Duration::from_millis(12);
/// Bindings change at most this often, so that a page cannot sweep the
/// keyboard by rebinding keys in a loop.
const MIN_CHANGE_INTERVAL: Duration = Duration::from_millis(500);

/// A binding as the web app stores it (`KeyboardEvent.code` or a DOM mouse
/// button: 1 middle, 3 back, 4 forward).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(tag = "kind", rename_all = "lowercase")]
pub enum Binding {
    Key { code: String },
    Mouse { button: u8 },
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Deserialize)]
pub struct Bindings {
    pub ptt: Option<Binding>,
    pub mute: Option<Binding>,
    pub deafen: Option<Binding>,
}

#[derive(Debug, Clone, Copy, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum Action {
    Mute,
    Deafen,
}

#[derive(Debug, Clone, Serialize)]
#[serde(tag = "type", rename_all = "lowercase")]
pub enum HotkeyEvent {
    Ptt { down: bool },
    Action { action: Action },
}

#[derive(Debug, Clone, Copy, Serialize)]
pub struct Status {
    /// The system lets the app read keys globally.
    pub supported: bool,
    /// macOS: Input Monitoring is granted; always true elsewhere.
    pub permitted: bool,
}

pub fn status() -> Status {
    platform::status()
}

/// macOS: shows the Input Monitoring prompt (once); no-op elsewhere.
pub fn request_permission() -> Status {
    platform::request_permission();
    platform::status()
}

/// A key or button in the platform's terms.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Input {
    Key(u32),
    Mouse(u32),
}

type Sink = Arc<dyn Fn(HotkeyEvent) + Send + Sync>;

struct Shared {
    /// Bindings in effect: push-to-talk, mute, deafen.
    active: [Option<Input>; 3],
    /// Requested bindings, applied once `MIN_CHANGE_INTERVAL` has passed.
    pending: Option<[Option<Input>; 3]>,
    changed_at: Option<Instant>,
    sink: Option<Sink>,
}

#[derive(Clone)]
pub struct Watcher {
    shared: Arc<(Mutex<Shared>, Condvar)>,
}

impl Watcher {
    pub fn start() -> Self {
        let shared = Arc::new((Mutex::new(Shared { active: [None; 3], pending: None, changed_at: None, sink: None }), Condvar::new()));
        let worker = Arc::clone(&shared);
        thread::Builder::new().name("hotkeys".into()).spawn(move || run(&worker)).expect("failed to start the hotkey thread");
        Self { shared }
    }

    /// Sets the channel that receives hotkey events (a page load replaces it).
    pub fn set_sink(&self, sink: impl Fn(HotkeyEvent) + Send + Sync + 'static) {
        let (lock, cv) = &*self.shared;
        lock.lock().unwrap().sink = Some(Arc::new(sink));
        cv.notify_all();
    }

    pub fn set(&self, bindings: &Bindings) {
        let resolve = |b: &Option<Binding>| b.as_ref().and_then(platform::resolve);
        let next = [resolve(&bindings.ptt), resolve(&bindings.mute), resolve(&bindings.deafen)];
        let (lock, cv) = &*self.shared;
        let mut s = lock.lock().unwrap();
        if s.pending.is_none() && s.active == next {
            return;
        }
        s.pending = Some(next);
        cv.notify_all();
    }

    /// Stops watching keys (server switch, page reload).
    pub fn clear(&self) {
        self.set(&Bindings::default());
    }
}

fn watching(s: &Shared) -> bool {
    s.sink.is_some() && s.active.iter().any(Option::is_some)
}

fn run(shared: &(Mutex<Shared>, Condvar)) {
    let (lock, cv) = shared;
    let mut backend: Option<platform::Backend> = None;
    let mut previous = [false; 3];
    let mut fresh = true;
    loop {
        // Wait until a page listens and something is bound; apply changes.
        let (active, sink) = {
            let mut s = lock.lock().unwrap();
            loop {
                if let Some(next) = s.pending {
                    let wait = s.changed_at.map_or(Duration::ZERO, |t| MIN_CHANGE_INTERVAL.saturating_sub(t.elapsed()));
                    if wait.is_zero() {
                        s.active = next;
                        s.pending = None;
                        s.changed_at = Some(Instant::now());
                        fresh = true;
                    } else if !watching(&s) {
                        s = cv.wait_timeout(s, wait).unwrap().0;
                        continue;
                    }
                }
                if let (true, Some(sink)) = (watching(&s), s.sink.clone()) {
                    break (s.active, sink);
                }
                if previous[0] {
                    if let Some(sink) = &s.sink {
                        sink(HotkeyEvent::Ptt { down: false });
                    }
                }
                previous = [false; 3];
                s = cv.wait(s).unwrap();
            }
        };
        if backend.is_none() {
            backend = platform::Backend::new();
        }
        let Some(keys) = backend.as_mut() else {
            // No way to read keys (for example no X display): try again later.
            thread::sleep(Duration::from_secs(5));
            continue;
        };
        keys.refresh();
        for (i, input) in active.iter().enumerate() {
            let down = input.is_some_and(|inp| keys.is_down(inp));
            if fresh {
                // A key held while it gets bound counts only after a new
                // press; a push-to-talk key that is no longer watched is let go.
                if i == 0 && previous[0] && !down {
                    sink(HotkeyEvent::Ptt { down: false });
                }
                previous[i] = down;
                continue;
            }
            if down == previous[i] {
                continue;
            }
            previous[i] = down;
            match i {
                0 => sink(HotkeyEvent::Ptt { down }),
                1 if down => sink(HotkeyEvent::Action { action: Action::Mute }),
                2 if down => sink(HotkeyEvent::Action { action: Action::Deafen }),
                _ => {}
            }
        }
        fresh = false;
        thread::sleep(POLL_INTERVAL);
    }
}
