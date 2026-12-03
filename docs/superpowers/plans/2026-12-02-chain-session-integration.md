# ChainDesk connection safeguards integration

> Execute inline using the executing-plans workflow. The original migration scope excluded publication. On 2026-12-03 the user explicitly authorized replacing Keyou430/Chaindesk with the corrected OmniProxy source while preserving Git history. Host proxy takeover and device acceptance remain outside this automated verification run.

**Goal:** Bring ChainDesk's bounded, cancellable, verified connection and rollback behavior into OmniProxy's primary desktop session path.

**Compatibility status (2026-12-03): FOUR REPORTED GAPS FIXED; AUTOMATED GATES PASSED.** The implementation and checks below do not constitute live acceptance of every mode combination. The focused review findings and their corrections are recorded at the end of this plan.

**Architecture:** Keep OmniProxy's Go compiler, multi-hop topology, Xray and controlled TUN. Prepare a candidate and its owned Xray process in isolation while retaining the working session. Apply and verify the actual working listener before committing the new session. Restore and recheck the previous configuration on failure; report recovery failure explicitly.

**Tech stack:** Existing Rust/Tokio, Tauri/Specta, React/TypeScript and Vitest. No new dependencies.

**Reference:** `desktop/src-tauri/src/feat/chain.rs`, copied from ChainDesk, and ChainDesk's M3 acceptance record. Prior device results remain evidence for the reference implementation only.

## Constraints and decisions

- Restrict changes to OmniProxy's desktop connection path and associated commands, UI and regression tests.
- Reuse the present checkout: OmniProxy has no initial commit, so a Git worktree cannot preserve its current untracked source.
- A 30-second connection budget includes serialization wait, preparation, working application and verification. Recovery has a separate bounded budget.
- Cancel must work while a connection is pending, without waiting on its operation lock. Canceling a switch retains or restores the prior verified session; disconnect additionally stops it.
- Keep the previous owned Xray alive until the new session commits. Candidate processes remain locally owned and are destroyed on failure/cancellation.
- Never label a failed restoration as connected; preserve cleanup errors and publish recovery-required state.
- Preserve existing topology, credential storage, system-proxy conflict handling and non-admin TUN fallback.
- Keep network/wake recovery on the same verified connection path.
- Direct command regression tests use a test-only Rust layout recursion limit of 256; production builds retain their existing limits and allocation behavior.

## Work and verification

- [x] Add transaction regression tests for preparation failure, apply/probe failure, cancellation, timeout, recovery failure and commit ordering. Six cases failed against the initial extracted sequence before the safeguards were implemented.
- [x] Implement bounded transaction orchestration and candidate/working-session ownership in `omni_session.rs` and `omni_session_transaction.rs`; add Xray ownership transfer without stopping the previous process prematurely.
- [x] Register a cancellation command, regenerate Specta bindings and connect a cancel action to the existing connection controls. Keep restored connection status visible after errors.
- [x] Run the targeted regression tests, Rust tests/checks, frontend tests/typecheck/build and architecture checks after changes converge. The desktop application was not started and host proxy/routes were not changed.
- [x] Review the actual changes against the reference and record the verification limits below.

## Observed results

- Rust binary tests: 13 passed, including 11 transaction/control cases, actual command rejection of invalid candidates, and the existing Go CLI/Xray command integration test.
- `cargo check --tests --offline --locked`: passed. Existing dead-code warnings remain.
- Frontend typecheck and Vite production build: passed; Vitest: 41 tests in 11 files passed; architecture checks: passed.
- Changed frontend files: no lint errors. The same 11 warning messages were confirmed against the original source backup; strict zero-warning lint is therefore not reported as passed.
- Independent read-only review identified a discarded network/wake recovery when the configuration operation lock was busy. Recovery now waits within the connection budget, with a regression case; the fix was reviewed again.
- ChainDesk source was left unchanged. No new physical-device, elevated TUN, full end-to-end provider-network or endurance acceptance was performed. Existing portable distribution archives were not rebuilt.
- 2026-12-03 follow-up: all five work items were checked against the implementation and existing verification records; `pnpm run gen:contract --check` passed against the current backend. The implementation and full test suites were not rerun or changed during this plan-conformance check.

## Compatibility review and corrections

- [x] Align hybrid startup with the compiler partition. The original local reproduction showed a one-node Xray plan but a two-node startup for VLESS + SS, and `XRAY_PROTOCOL_UNSUPPORTED` for VLESS + Snell. Go now returns `xrayHopCount`; the working session and unlock sandbox validate and use that prefix. Go regression tests parse the resulting Mihomo tails; the desktop command test checks both partitions, invalid boundaries and actual local Xray startup.
- [x] Reconcile Simple/Pro ownership. A saved Pro session may recover only while its exact committed `Arc<Mapping>` remains active. Simple success/disconnect retires stale Pro state and Xray ownership; failed switches retain or restore the original identity. Both controllers preserve the previous runtime during rollback, including its expected IPv4 and controlled TUN state. A regression covers replacement with equal content, disconnect and restoration of the same identity. Core-exit cleanup retains private-runtime cleanup for the owning controller.
- [x] Preserve current proxy intent. Shared UI commands and tray/hotkey toggles record an independent revision before awaiting writes. Connection and rollback writes reconcile against intervening user actions, including off/on/off; a newer explicit foreground connection may supersede an older intent. Simple and Pro commits synchronize the same tracker. Recording an intent does not grant chain-validation permission. Three policy regressions cover concurrent disable, a later foreground connection and intervening toggles.
- [x] Synchronize live Omni state. Backend status changes carry monotonically increasing revisions. The existing app store owns initial/focus/visible-two-second reads; Pro reads shared state and publishes command responses through the same revision check. Two regressions cover background recovery failure and stale poll/command responses.

The original compatibility review compiled isolated fixtures and traced actual producers/consumers without changing host proxy/routes. The follow-up fixes above have now been implemented and reviewed through the same call paths. No new dependencies were introduced.

Follow-up verification: Go tests (all 10 packages), `go vet` and rebuilt `omnicore-cli.exe` passed; 17 Rust binary tests and `cargo check --tests --offline --locked` passed; IPC bindings were regenerated and checked; 43 frontend tests in 11 files, typecheck/Vite production build, architecture checks and changed-frontend formatting passed. The full frontend run exited successfully but reported two worker shutdown timeouts; a focused rerun of those two files exited normally with 10 tests passing. Changed frontend lint has no errors and retains the original 11 warnings. A test fixture initially misread `ParseURI`'s boolean result as an error; it was corrected before the successful Go run.

Actual Windows mode switching with provider credentials, elevated TUN, physical Android devices, macOS/Linux GUI builds and endurance tests were not repeated. Existing distribution archives remain from the earlier revision.
