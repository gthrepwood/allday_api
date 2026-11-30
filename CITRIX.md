# Disable Citrix Hotkeys

1. Close all Citrix/ICA sessions.
2. Edit `~/.ICAClient/wfclient.ini` and `~/.ICAClient/All_Regions.ini`.
3. For each `Hotkey1`..`Hotkey15`, set both `Char` and `Shift` to `(none)`:
   ```
   Hotkey1Char=(none)
   Hotkey1Shift=(none)
   ...
   Hotkey15Char=(none)
   Hotkey15Shift=(none)
   ```
4. Save and restart Citrix Workspace/ICA client.
5. Verify Ctrl+Shift+T (and other hotkeys) pass through to apps inside the session.
