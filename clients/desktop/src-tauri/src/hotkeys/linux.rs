//! Linux: the X11 keymap (XQueryKeymap) covers keys of all X11 programs.
//! Wayland does not let programs read keys of other windows, so global
//! hotkeys are reported as unsupported there. Side mouse buttons are not
//! part of the X11 pointer state; only the middle button can be bound.

use std::os::raw::{c_char, c_int, c_uint};
use std::ptr;

use x11_dl::xlib::{Button2Mask, Display, Window, Xlib};

use super::{Binding, Input, Status};
use crate::keymap::scan_code;

fn wayland() -> bool {
    std::env::var_os("WAYLAND_DISPLAY").is_some()
}

pub fn status() -> Status {
    let supported = !wayland() && std::env::var_os("DISPLAY").is_some();
    Status { supported, permitted: supported }
}

pub fn request_permission() {}

pub fn resolve(binding: &Binding) -> Option<Input> {
    match binding {
        // X11 key codes are evdev codes plus 8.
        Binding::Key { code } => scan_code(code).map(|c| Input::Key(u32::from(c) + 8)),
        Binding::Mouse { button: 1 } => Some(Input::Mouse(Button2Mask)),
        Binding::Mouse { .. } => None,
    }
}

pub struct Backend {
    xlib: Xlib,
    display: *mut Display,
    root: Window,
    keys: [c_char; 32],
    buttons: c_uint,
}

// SAFETY: the display connection is only used by the hotkey thread.
unsafe impl Send for Backend {}

impl Backend {
    pub fn new() -> Option<Self> {
        if wayland() {
            return None;
        }
        let xlib = Xlib::open().ok()?;
        // SAFETY: opens the default display; checked for null below.
        let display = unsafe { (xlib.XOpenDisplay)(ptr::null()) };
        if display.is_null() {
            return None;
        }
        // SAFETY: display is a valid connection.
        let root = unsafe { (xlib.XDefaultRootWindow)(display) };
        Some(Self { xlib, display, root, keys: [0; 32], buttons: 0 })
    }

    pub fn refresh(&mut self) {
        // SAFETY: valid display and buffers owned by self.
        unsafe {
            (self.xlib.XQueryKeymap)(self.display, self.keys.as_mut_ptr());
            let (mut root, mut child): (Window, Window) = (0, 0);
            let (mut rx, mut ry, mut wx, mut wy): (c_int, c_int, c_int, c_int) = (0, 0, 0, 0);
            let mut mask: c_uint = 0;
            (self.xlib.XQueryPointer)(self.display, self.root, &mut root, &mut child, &mut rx, &mut ry, &mut wx, &mut wy, &mut mask);
            self.buttons = mask;
        }
    }

    pub fn is_down(&self, input: Input) -> bool {
        match input {
            Input::Key(code) => {
                let byte = (code / 8) as usize;
                byte < self.keys.len() && (self.keys[byte] as u8) & (1 << (code % 8)) != 0
            }
            Input::Mouse(mask) => self.buttons & mask != 0,
        }
    }
}

impl Drop for Backend {
    fn drop(&mut self) {
        // SAFETY: closes the connection opened in new().
        unsafe {
            (self.xlib.XCloseDisplay)(self.display);
        }
    }
}
