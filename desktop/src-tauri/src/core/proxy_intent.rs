use parking_lot::Mutex;

#[derive(Clone, Copy, Default)]
pub(crate) struct ProxyIntent {
    pub revision: u64,
    pub enabled: Option<bool>,
}

#[derive(Default)]
pub(super) struct ProxyIntentTracker(Mutex<ProxyIntent>);

impl ProxyIntentTracker {
    pub fn snapshot(&self) -> ProxyIntent {
        *self.0.lock()
    }

    pub fn record(&self, enabled: bool) {
        let mut intent = self.0.lock();
        intent.revision = intent.revision.saturating_add(1);
        intent.enabled = Some(enabled);
    }

    pub fn resolve(&self, baseline: ProxyIntent, planned: bool) -> (u64, bool) {
        let current = self.snapshot();
        let enabled = if current.revision == baseline.revision {
            planned
        } else {
            current.enabled.unwrap_or(planned)
        };
        (current.revision, enabled)
    }

    pub fn commit_if_unchanged(&self, baseline: ProxyIntent, enabled: bool) {
        let mut current = self.0.lock();
        if current.revision == baseline.revision {
            current.revision = current.revision.saturating_add(1);
            current.enabled = Some(enabled);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn manual_disable_during_connection_overrides_the_planned_proxy() {
        let tracker = ProxyIntentTracker::default();
        let baseline = tracker.snapshot();
        tracker.record(false);
        assert!(!tracker.resolve(baseline, true).1);
        tracker.commit_if_unchanged(baseline, true);
        assert_eq!(tracker.snapshot().enabled, Some(false));
    }

    #[test]
    fn a_new_foreground_connection_can_supersede_an_older_disable() {
        let tracker = ProxyIntentTracker::default();
        tracker.record(false);
        let baseline = tracker.snapshot();
        assert!(tracker.resolve(baseline, true).1);
        tracker.commit_if_unchanged(baseline, true);
        assert_eq!(tracker.snapshot().enabled, Some(true));
    }

    #[test]
    fn intervening_toggles_are_detected_even_when_the_value_returns_to_its_start() {
        let tracker = ProxyIntentTracker::default();
        tracker.record(false);
        let baseline = tracker.snapshot();
        tracker.record(true);
        tracker.record(false);
        assert!(!tracker.resolve(baseline, true).1);
    }
}
