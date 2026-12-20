//! Platforms without a way to read keys globally.

use super::{Binding, Input, Status};

pub fn status() -> Status {
    Status { supported: false, permitted: false }
}

pub fn request_permission() {}

pub fn resolve(_binding: &Binding) -> Option<Input> {
    None
}

pub struct Backend;

impl Backend {
    pub fn new() -> Option<Self> {
        None
    }

    pub fn refresh(&mut self) {}

    pub fn is_down(&self, _input: Input) -> bool {
        false
    }
}
