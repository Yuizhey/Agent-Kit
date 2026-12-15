# Release verification

The Process Panel workflow builds and extracts the native package on macOS, Windows, and Ubuntu.
It checks that the executable serves its embedded UI, rejects a non-loopback HTTP host, and leaves non-loopback interfaces free.
The same check enables and disables the sign-in registration without restarting the computer.
HTTP tests check saved preferences across a service restart and verify all four events at the notification adapter without a browser.

The table records local verification for issue #8 on 2026-12-15. Add results for each release package as you verify it.

| Platform | Install and open package | Start after reboot and sign-in | Native notifications with tab closed | Installed coding agents | Docker Desktop |
| --- | --- | --- | --- | --- | --- |
| macOS 15.5 arm64 | Extracted package served the UI and recorded history with no browser | LaunchAgent started the package under `launchd`. Reboot and sign-in pending | AppleScript accepted a sample notification. Desktop display pending | Codex fixture showed its listening port and a confirmed session | Compose readiness and shared database checks passed on Docker Desktop with Compose 2.29.7 |
| Windows | Pending | Pending | Pending | Pending | Pending |
| Linux | Pending | Pending | Pending | Pending | Pending |

Untested combinations include macOS Intel, Windows and Linux desktop sign-in, and native notification display on all three platforms.
Installed coding agents other than Codex remain untested. Windows and Linux Docker Desktop remain untested.

## Manual checks

1. Extract the package and run the executable from its permanent location.
2. Open the loopback address that the service prints.
3. Enable startup in Settings.
4. Reboot and sign in.
5. Check that the panel recorded events before you opened the browser.
6. Disable startup in Settings.
7. Reboot and sign in again.
8. Check that the service stayed stopped.
9. Start the service and enable one notification at a time.
10. Close the browser tab.
11. Trigger the selected event with a disposable project or process.
12. Confirm that the desktop shows one notification.
13. Clear that notification preference and repeat the event.
14. Confirm that the desktop stays quiet.
15. Start a disposable server from each installed coding agent and record its launch source in the panel.
16. Start a disposable Docker Desktop Compose group and verify that the panel lists its containers.
