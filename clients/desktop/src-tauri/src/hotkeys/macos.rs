//! macOS: Core Graphics reports the hardware key and button state. Reading
//! keys while another app is active needs the Input Monitoring permission.

use super::{Binding, Input, Status};
use crate::keymap::mac_key;

/// kCGEventSourceStateHIDSystemState
const HID_SYSTEM_STATE: i32 = 1;

#[link(name = "CoreGraphics", kind = "framework")]
extern "C" {
    fn CGEventSourceKeyState(state: i32, key: u16) -> bool;
    fn CGEventSourceButtonState(state: i32, button: u32) -> bool;
    fn CGPreflightListenEventAccess() -> bool;
    fn CGRequestListenEventAccess() -> bool;
}

pub fn status() -> Status {
    // SAFETY: Core Graphics calls without arguments.
    let permitted = unsafe { CGPreflightListenEventAccess() };
    Status { supported: true, permitted }
}

pub fn request_permission() {
    // SAFETY: shows the system prompt the first time; returns immediately.
    unsafe {
        CGRequestListenEventAccess();
    }
}

pub fn resolve(binding: &Binding) -> Option<Input> {
    match binding {
        Binding::Key { code } => mac_key(code).map(|k| Input::Key(u32::from(k))),
        // kCGMouseButtonCenter = 2, further buttons follow.
        Binding::Mouse { button: 1 } => Some(Input::Mouse(2)),
        Binding::Mouse { button: b @ (3 | 4) } => Some(Input::Mouse(u32::from(*b))),
        Binding::Mouse { .. } => None,
    }
}

pub struct Backend;

impl Backend {
    pub fn new() -> Option<Self> {
        Some(Self)
    }

    pub fn refresh(&mut self) {}

    pub fn is_down(&self, input: Input) -> bool {
        // SAFETY: Core Graphics state queries with plain values.
        unsafe {
            match input {
                Input::Key(k) => CGEventSourceKeyState(HID_SYSTEM_STATE, k as u16),
                Input::Mouse(b) => CGEventSourceButtonState(HID_SYSTEM_STATE, b),
            }
        }
    }
}
