//! Windows: `GetAsyncKeyState` reports keys and mouse buttons system-wide
//! without any permission.

use windows_sys::Win32::UI::Input::KeyboardAndMouse::{GetAsyncKeyState, MapVirtualKeyW, MAPVK_VSC_TO_VK_EX};

use super::{Binding, Input, Status};
use crate::keymap::{windows_key, WindowsKey};

pub fn status() -> Status {
    Status { supported: true, permitted: true }
}

pub fn request_permission() {}

pub fn resolve(binding: &Binding) -> Option<Input> {
    match binding {
        Binding::Key { code } => {
            let vk = match windows_key(code)? {
                WindowsKey::Virtual(vk) => u32::from(vk),
                // SAFETY: plain Win32 call without pointers.
                WindowsKey::Scan(scan) => unsafe { MapVirtualKeyW(u32::from(scan), MAPVK_VSC_TO_VK_EX) },
            };
            (vk != 0).then_some(Input::Key(vk))
        }
        // VK_MBUTTON, VK_XBUTTON1, VK_XBUTTON2
        Binding::Mouse { button: 1 } => Some(Input::Mouse(0x04)),
        Binding::Mouse { button: 3 } => Some(Input::Mouse(0x05)),
        Binding::Mouse { button: 4 } => Some(Input::Mouse(0x06)),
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
        let (Input::Key(vk) | Input::Mouse(vk)) = input;
        // SAFETY: plain Win32 call without pointers.
        let state = unsafe { GetAsyncKeyState(vk as i32) };
        (state as u16) & 0x8000 != 0
    }
}
