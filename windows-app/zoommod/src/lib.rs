//! Wbudowany zoom Horizon Launcher Plus.
//!
//! Przytrzymaj klawisz C, aby przybliżyć widok, i kręć kółkiem myszy,
//! aby zoomować dalej. Nie ma limitu produktowego typu 10x/50x:
//! każde kliknięcie kółka mnoży powiększenie, aż do bardzo wysokiego
//! bezpiecznika numerycznego (1 000 000x), który chroni tylko przed
//! przepełnieniem liczb zmiennoprzecinkowych. Silnik gry może dodatkowo
//! przycinać skrajne FOV przy renderowaniu projekcji.
//!
//! Implementacja własna, oparta wyłącznie o publiczne API modów Horizona
//! (`zoom`, `mouse_scrolling`, `client_tick_post`, rejestracja klawisza).
use std::sync::Mutex;

use mod_api::{
    ClientHost, ClientTickPostEvent, Flow, Hooks, KeyConflictContext, KeyRegistration,
    MouseScrollingEvent, RegistrationContext, Registrar, ZoomEvent,
};

pub const ID: &str = "horizon_plus_zoom";
pub const KEY: &str = "zoom";
pub const DEFAULT_KEY: &str = "key.keyboard.c";
/// Powiększenie tuż po wciśnięciu klawisza.
pub const START: f32 = 4.0;
/// Najmniejsze powiększenie przy odkręcaniu kółka w dół.
pub const MIN: f32 = 1.25;
/// Bezpiecznik numeryczny, nie limit produktowy.
pub const MAX_SAFETY: f32 = 1_000_000.0;
/// Mnożnik na jeden krok kółka myszy.
pub const STEP: f32 = 1.25;

/// Zoom po `steps` krokach kółka (ujemne = oddalanie).
pub fn zoom_after_scroll(current: f32, steps: f32) -> f32 {
    if !current.is_finite() || !steps.is_finite() {
        return START;
    }
    (current * STEP.powf(steps)).clamp(MIN, MAX_SAFETY)
}

#[derive(Debug, Default)]
pub struct State {
    held: Option<f32>,
}

impl State {
    pub fn idle(&self) -> bool {
        self.held.is_none()
    }

    /// Podąża za klawiszem: wciśnięcie w grze startuje zoom, puszczenie kończy.
    pub fn key(&mut self, down: bool, may_start: bool) {
        if !down {
            self.held = None;
        } else if self.held.is_none() && may_start {
            self.held = Some(START);
        }
    }

    pub fn wheel(&mut self, steps: f32) -> bool {
        let Some(zoom) = &mut self.held else {
            return false;
        };
        *zoom = zoom_after_scroll(*zoom, steps);
        true
    }

    pub fn view(&self) -> Option<mod_api::Zoom> {
        let factor = self.held?;
        Some(mod_api::Zoom {
            factor,
            smooth: true,
            // Wolniejsze obracanie proporcjonalne do powiększenia,
            // z dolnym bezpiecznikiem, żeby mysz nie stanęła całkiem.
            turn: (1.0 / factor).max(0.000_001),
        })
    }
}

#[derive(Default)]
struct PlusZoom {
    state: Mutex<State>,
}

impl PlusZoom {
    fn state(&self) -> std::sync::MutexGuard<'_, State> {
        self.state.lock().unwrap_or_else(|e| e.into_inner())
    }

    fn follow_key(&self, host: &dyn ClientHost) {
        let down = host.is_down(ID, KEY);
        let idle = self.state().idle();
        let may_start = down && idle && host.playing() && host.on(ID);
        self.state().key(down, may_start);
    }
}

#[mod_api::horizon_mod]
impl Hooks for PlusZoom {
    fn register(&self, r: &mut dyn Registrar, _: &RegistrationContext) {
        r.register_key_mapping(
            KeyRegistration::new(KEY, DEFAULT_KEY)
                .label("key.horizon_plus_zoom.zoom")
                .context(KeyConflictContext::InGame),
        );
    }

    fn client_tick_post(&self, host: &mut dyn ClientHost, _: &mut ClientTickPostEvent) {
        self.follow_key(host);
    }

    fn zoom(&self, host: &dyn ClientHost, _: &mut ZoomEvent) -> Option<mod_api::Zoom> {
        self.follow_key(host);
        self.state().view()
    }

    /// Przy przytrzymanym C kółko zoomuje zamiast zmieniać hotbar.
    fn mouse_scrolling(&self, host: &mut dyn ClientHost, event: &mut MouseScrollingEvent) -> Flow {
        self.follow_key(host);
        if self.state().wheel(event.scroll[1] as f32) {
            Flow::Cancel
        } else {
            Flow::Continue
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn scroll_has_no_product_limit() {
        let mut z = START;
        for _ in 0..60 {
            z = zoom_after_scroll(z, 1.0);
        }
        assert!(z > 50.0, "po 60 krokach ma być daleko za 50x, jest {z}");
        assert!(z > 10_000.0, "i za 10 000x, jest {z}");
    }

    #[test]
    fn safety_cap_only() {
        assert_eq!(zoom_after_scroll(MAX_SAFETY, 100.0), MAX_SAFETY);
        assert_eq!(zoom_after_scroll(MIN, -100.0), MIN);
    }

    #[test]
    fn hold_scroll_release() {
        let mut s = State::default();
        s.key(true, false);
        assert_eq!(s.view(), None);
        s.key(true, true);
        assert_eq!(s.view().map(|v| v.factor), Some(START));
        assert!(s.wheel(1.0));
        assert_eq!(s.view().map(|v| v.factor), Some(START * STEP));
        s.key(false, false);
        assert_eq!(s.view(), None);
        assert!(!s.wheel(1.0));
    }
}
