//! Wbudowany zoom Horizon Launcher Plus — bez limitu.
//! Przytrzymaj C i kręć kółkiem: każde kręcenie przybliża bardziej,
//! bez ściany 50x/1000x/1 000 000x. Stan jest logarytmiczny (f64),
//! więc rośnie po tysiącach kroków bez przepełnienia, a odkręcanie
//! działa także z bardzo dużych wartości. Do API Horizona trafia
//! skończony factor f32 (sufit techniczny 1e30 chroni przed inf/NaN;
//! silnik może wcześniej przycinać skrajne FOV). Opcjonalny limit
//! MAX > 0 ustawia launcher tylko na życzenie użytkownika.
//! Dlaczego logarytm: mnożenie factor f32 po kilkuset krokach
//! przepełniłoby się do inf, a twardy cap byłby odczuwalną ścianą.
//! Dodawanie stałej do logarytmu nigdy się nie przepełnia przy
//! realistycznej liczbie kroków, zachowuje stały mnożnik 1,25 na
//! krok przy każdej skali i pozwala odkręcać zoom w dół z dowolnie
//! dużego powiększenia, krok po kroku, tak samo jak się go nakręcało.
//! Jedyny sufit to TECHNICAL_MAX dla wartości factor przekazywanej
//! do API: chroni przed inf/NaN w f32. Nie zatrzymuje on stanu —
//! dalsze kręcenie nadal zwiększa logarytm, a odkręcanie najpierw
//! schodzi z tego zapasu, potem obraz oddala się normalnie.
//! Zoom powiększa tylko teren już rysowany; daleki widok daje LOD.
//! Na serwerach obowiązują zasady serwera dotyczące zoomu.
//! Implementacja własna, tylko publiczne API modów Horizona.
use std::sync::Mutex;
use mod_api::{
    ClientHost, ClientTickPostEvent, Flow, Hooks, KeyConflictContext, KeyRegistration,
    MouseScrollingEvent, RegistrationContext, Registrar, ZoomEvent,
};
pub const ID: &str = "horizon_plus_zoom";
pub const KEY: &str = "zoom";
pub const DEFAULT_KEY: &str = "key.keyboard.c";
pub const START: f64 = 4.0; // powiększenie po wciśnięciu klawisza
pub const MIN: f64 = 1.25; // najmniejsze przy odkręcaniu w dół
pub const MAX: f64 = 0.0;
pub const TECHNICAL_MAX: f32 = 1e30; // sufit factor f32, nie limit zooma
pub const STEP: f64 = 1.25; // mnożnik na krok kółka myszy
/// Logarytm powiększenia po krokach kółka; max = 0 znaczy bez limitu:
/// każdy dodatni krok zawsze zwiększa stan, nie ma ściany.
pub fn zoom_log_after_scroll(current_log: f64, steps: f64, max: f64) -> f64 {
    let start = if max > 0.0 { START.min(max) } else { START };
    if !current_log.is_finite() || !steps.is_finite() { return start.ln(); }
    let z = (current_log + steps * STEP.ln()).max(MIN.ln());
    if max > 0.0 { z.min(max.ln()) } else { z }
}
/// Skończony factor dla API Horizona ze stanu logarytmicznego.
pub fn zoom_factor_from_log(log_factor: f64) -> f32 {
    if log_factor.is_nan() || log_factor == f64::NEG_INFINITY { return MIN as f32; }
    if log_factor >= (TECHNICAL_MAX as f64).ln() { return TECHNICAL_MAX; }
    (log_factor.exp() as f32).max(MIN as f32)
}
#[derive(Debug, Default)]
pub struct State { held: Option<f64> } // logarytm powiększenia
impl State {
    pub fn idle(&self) -> bool { self.held.is_none() }
    /// Wciśnięcie w grze startuje zoom, puszczenie kończy.
    pub fn key(&mut self, down: bool, may_start: bool) {
        if !down { self.held = None; }
        else if self.held.is_none() && may_start {
            let start = if MAX > 0.0 { START.min(MAX) } else { START };
            self.held = Some(start.ln());
        }
    }
    pub fn wheel(&mut self, steps: f32) -> bool {
        let Some(log) = &mut self.held else { return false; };
        *log = zoom_log_after_scroll(*log, steps as f64, MAX);
        true
    }
    pub fn view(&self) -> Option<mod_api::Zoom> {
        let log = self.held?;
        Some(mod_api::Zoom {
            factor: zoom_factor_from_log(log),
            smooth: true,
            // Wolniejsze obracanie proporcjonalne do powiększenia.
            turn: ((-log).exp() as f32).clamp(1e-12, 1.0),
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
    fn scroll_never_hits_a_wall() {
        // Tysiące kroków: stan rośnie przy każdym, bez inf/NaN.
        let mut log = START.ln();
        for _ in 0..10_000 {
            let next = zoom_log_after_scroll(log, 1.0, 0.0);
            assert!(next > log, "każdy krok ma przybliżać bardziej");
            assert!(next.is_finite());
            log = next;
        }
        // Dawno za 50x, 1000x i 1 000 000x.
        assert!(log > 1_000_000f64.ln());
        let factor = zoom_factor_from_log(log);
        assert!(factor.is_finite() && factor > 0.0);
    }

    #[test]
    fn scroll_back_from_huge_values() {
        let mut log = START.ln();
        for _ in 0..5_000 {
            log = zoom_log_after_scroll(log, 1.0, 0.0);
        }
        let huge = log;
        for _ in 0..5_000 {
            let next = zoom_log_after_scroll(log, -1.0, 0.0);
            assert!(next < log, "odkręcanie ma działać z dużych wartości");
            log = next;
        }
        assert!(huge > log);
        assert!((log - START.ln()).abs() < 1e-9);
        assert_eq!(zoom_log_after_scroll(MIN.ln(), -100.0, 0.0), MIN.ln());
    }

    #[test]
    fn optional_limit_only_when_chosen() {
        assert_eq!(zoom_log_after_scroll(START.ln(), 10_000.0, 50.0), 50f64.ln());
        assert_eq!(zoom_log_after_scroll(START.ln(), 10_000.0, 1000.0), 1000f64.ln());
        // Start nie przekracza opcjonalnego limitu poniżej 4x.
        assert_eq!(zoom_log_after_scroll(f64::NAN, 1.0, 2.0), 2f64.ln());
    }

    #[test]
    fn factor_is_always_finite() {
        for log in [f64::NAN, f64::NEG_INFINITY, -1e9, 0.0, 100.0, 1e9] {
            let f = zoom_factor_from_log(log);
            assert!(f.is_finite() && f >= MIN as f32, "log={log} factor={f}");
        }
    }

    #[test]
    fn hold_scroll_release() {
        let mut s = State::default();
        s.key(true, false);
        assert_eq!(s.view(), None);
        s.key(true, true);
        assert_eq!(s.view().map(|v| v.factor), Some(START as f32));
        for _ in 0..2_000 {
            assert!(s.wheel(1.0));
        }
        let v = s.view().unwrap();
        assert!(v.factor.is_finite() && v.factor > 1_000_000.0);
        assert!(v.turn.is_finite() && v.turn > 0.0);
        s.key(false, false);
        assert_eq!(s.view(), None);
        assert!(!s.wheel(1.0));
    }
}
