# ZZZ Mod Configurator: a mod manager for Zenless Zone Zero

A free ZZZ mod manager for Windows. Find and install Zenless Zone Zero mods from GameBanana, switch them on and off, keep them up to date,
and change their hotkeys and looks without editing `.ini` files. It works with ZZMI and XXMI, and can set both up for you.

**[Download the latest version](https://github.com/fgxdu00/zzz-mod-manager/releases/latest)**

![The Mods page of the Zenless Zone Zero mod manager, with installed mods, switches and presets](docs/mods.jpg)

- **Install mods with one click** from GameBanana, inside the app, with a download queue.
- **Find conflicts**: see which mods change the same thing or share a hotkey, and switch off only the part that is in the way.
- **Presets**: change your whole set of mods at once.
- **Mod updates**: the app marks mods that have a newer version on GameBanana.
- **Bake and hotkeys**: lock the look you like, change a mod's keys, or hide the "created by" text on the screen.
- **Reload in game**: changes load while the game runs.
- **Undo**: the app keeps a backup of everything it changes or removes, unless you switch backups of mods off.

![Conflicts between Zenless Zone Zero mods, with buttons to disable a mod or only a part of it](docs/conflicts.jpg)

## Download

1. Get `ZZZ-Mod-Configurator-<version>.zip` from the [latest release](https://github.com/fgxdu00/zzz-mod-manager/releases/latest).
   The "Source code" files there are only for building the app yourself.
2. Unpack it into a folder of its own where you can write files, not `Program Files`. The app keeps its settings, backups and XXMI next to itself.
3. Open `ZZZ Mod Configurator.exe` and press **Set up XXMI**. To only edit the mods of another manager, paste its path in Settings instead.

It runs on 64-bit Windows 10 and 11, with nothing else to install. The window needs Microsoft Edge WebView2, which is part of
Windows 11; without it the app opens in the browser. The app is not signed, so Windows may say it does not know it.

This is a fan project. It is not connected to HoYoverse, GameBanana or the makers of XXMI. Using mods is at your own risk.

## All features

- **Browse** GameBanana: search, categories, sorting, pictures, description and comments. Install a mod or
  one of its files with a click (zip, 7z, rar and tar) or put several files together into one mod, see which mods you have and which have an update.
  Filter by kind (skins, UI, other), character, adult mods, and mods you do not have yet.
- **Downloads**: a queue that loads one mod at a time with full speed. Drag the mods, use the arrows or **Download first** to
  change the order; a mod that has to step back keeps what it has. If GameBanana does not answer for one, the next one goes ahead.
  The page shows everything that is loading, waiting or finished, with progress, time left, speed over the last minute and room on
  the disks. Downloads that were not finished go on at the next start.
  Every mod there has its buttons: enable or disable (before it is installed, too), pause, start over and cancel while it loads;
  reinstall or update, show, remove and favorite once it is installed; install again after you removed it.
- **Fast download**: loads each file over several connections. GameBanana's servers differ a lot in speed, so every connection
  asks for a server of its own, and slow ones are replaced. A server that is still looking for the file gets the time it needs. The Browse tab of the settings has the switch and the number (1 to 16).
  If GameBanana does not answer, the app waits and tries again by itself for up to about 25 minutes, and what is loaded stays.
- **Mod updates**: at every start the app looks at the GameBanana page of each installed mod and marks the ones with a
  newer version. **Check for updates** on the Mods page does it again. It only looks; press **Update** to install one.
  Mods that did not come from GameBanana are listed under **added by you** and are not looked up.
- **Add mod**: takes a mod from your own files, as an archive, a folder or loose files, picked or dropped on the window.
  Choose its name, character and picture. The files are copied; yours stay where they are. **Add newer version** on the
  mod's page replaces it, and Settings, Backups brings the old one back.
- **Parts**: many mods hold several parts, such as one per character. Switch a single part off and use another mod in its
  place. The app offers this when two mods clash, and an update keeps the part off.
- **Reinstall** a mod with one click, on its page, in the right-click menu or in Browse. If it has several files, you tick
  the ones you want. The old one is replaced, and Settings, Backups can bring it back.
- **Remove** a mod, on its card, its page, in the right-click menu or in Browse. It leaves the mods folder; Settings, Backups can bring it back.
- **Update preview**: updating a mod also takes the new pictures from its page. Right-click a mod to take only the pictures.
- **Look closer** at a mod's pictures: zoom with the wheel, drag, fit, actual size, rotate, next and previous.
- **Presets**: named choices of mods. Using one enables its mods and disables all others, with Undo. If you switch mods while one is in use,
  the app offers to save that in the preset or to put it back. Switch on the Presets page or
  at the top of the Mods page.
- **Enable or disable** mods, with a switch on every mod, also in Browse.
- **Bake**: locks the look you picked and switches the mod's hotkeys off. Works on many mods at once.
- **Unbake**: brings the hotkeys back and keeps your look. Also works on files baked by ZZ Bind Manager.
- **Hotkeys**: change a key or switch it off. The app warns if something else uses that key.
- **"Created by" message**: hides the green text at the bottom left. **Remove credits** on the Mods page does it for all
  installed mods with one click, and Undo or the Backups tab of the settings brings the text back.
- **Conflicts**: hotkeys shared by several mods, by the mod loader or by the game; two mods that change
  the same part; baked mods the game still overrides; missing files; bakes lost in a mod update.
- **Saved looks**: keeps a look of a mod under a name.
- **History**: the mods you viewed and installed in Browse, by day, with search. Works like the history of a web browser.
- **Broken mods**: click the bug on a mod that does not work right. It is only a note for you and changes nothing in the mod.
  The Mods page can show only these, and Browse still marks them after you removed them.
- **Favorites**: click the star on a mod, in Browse or in your own list, to keep it for later. The Favorites tab shows all of
  them, only the installed ones, or only those you have not installed yet.
- **Backups**, in Settings: undoes any save, byte for byte. You choose how long backups stay and how much space they take.

Sort by character, name, enabled, baked, date added or date changed. Press **Select** to pick several mods and change them together. Right-click a mod to enable or disable it, open its GameBanana page in Browse, open its folder, copy its name or remove it. The mouse's back and forward buttons work.

The app follows the mods folder by itself: mods you add, remove or switch in the mod manager show up
within a few seconds, with their pictures.

You see every changed line before it is saved. If the game runs with the app's own XXMI, it loads changes by itself.
With another manager, press F10 in game.

## XXMI and the game

**Set up XXMI** installs the official [XXMI Launcher](https://github.com/SpectrumQT/XXMI-Launcher), its library and
[ZZMI](https://github.com/leotorrez/ZZMI-Package) (all GPLv3, downloaded from their release pages and checked by signature)
into `XXMI` next to the app. It can copy the mods of another manager, with what is on or off, the looks saved in game and
XXMI's settings. The other manager's folder is only read.

**Play** opens the launcher, or starts the game right away with **Skip XXMI launcher** in Settings. The launcher updates
XXMI and ZZMI, as it always does. That covers the loader. A mod whose model changed in a game update needs a new
version from its author; the Mods page shows which mods have one.

Two things are set in `d3dx.ini`, and both have a switch in Settings, Game:

- `cache_shaders = 1` keeps a shader cache.
- When you change mods while the game is running, the app presses F10 for you. For that it sets `additional_foreground_window`, so
  the mod loader also listens while the app's window is in front. The game stays where it is, but must not be minimized. A game
  that was started before this was set has to be started once more. The buttons under **Play** press F10 (load the mods again) and
  F6 (show or hide all character mods).

Windows does not let a normal program send keys to the game, which runs as administrator. So the app can load changes only while
its own window is in front. **Run as administrator** in Settings, General lifts that: a finished download then loads while you play.
Windows asks for permission at every start of the app. The app's window itself keeps normal rights, so dropping files on it works.

## Update

From version 2.7.0 on, the app updates itself. It looks at the [releases](https://github.com/fgxdu00/zzz-mod-manager/releases)
when it starts and every few hours, shows what is new, downloads the new version, checks it against the checksum that GitHub publishes, installs it and opens again.
It waits while mods are downloading, the game is running or something is not saved, and **Later** puts it off until the next start. It never replaces itself with an older version. **Settings, Updates** shows what is new, lets you choose
**Only tell me** or **Don't look for them**, and can go back to the previous version. Your mods, settings and backups stay as they are.

If you have an older version: get the new one from the latest release, close the app and replace its `ZZZ Mod Configurator.exe`. Keep the
`data` and `XXMI` folders. You can also put the file into `data\update`, even while the app is open.

## What it writes

- Inside the mods folder: only `.ini` files of mods, and only after you press Save. An original line stays in
  the file as a comment that starts with `;zmc-`, so a mod can be reset even without the app's backups.
- Enabling or disabling a mod, or a part of it, renames its folder or `.ini` file: a name that starts with `DISABLED_` is off. The mod loader and
  FlairX use the same rule.
- Installing puts one new folder into `Mods\<Character>`, with the `mod.json` and pictures FlairX uses. New mods are
  disabled unless you tick the box. Programs and scripts in an archive are left out.
- Updating takes the old folder out as a whole and keeps it in `data\kept`. Undoing an install does the same with the
  new one. Removing a mod does it too. It stays there until you delete it, or choose in Settings, Backups how long to keep it.
- In the app's own XXMI: the two options in `d3dx.ini` named above.
- Next to the app, in `data`: settings, presets, saved looks, the list of downloads, a log of download speeds (`downloads.log`), browsing history, and backups from before each save.
  Keep this folder. The previous version of the app is in `data\previous`.

The mod manager's own files are only read.

## Build

Needs Go 1.26.

```
go test ./...
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o "dist/ZZZ Mod Configurator.exe" .
```

`rsrc_windows_amd64.syso` holds the icon and version. Rebuild it with `go-winres make --arch amd64` after a change in `winres`.

To publish a version: set it in `winres/winres.json`, describe it in `CHANGELOG.md`, push to `main`, then open **Actions, release, Run workflow** on
GitHub. That tests and builds the app and publishes it, and every installed app from 2.7.0 on gets it.

To also test on copies of real mods: `ZMC_LAB=<folder with copies> go test ./internal/app -run Lab -v`.

| Folder | Content |
| --- | --- |
| `internal/ini` | reads and edits `.ini` files without losing a byte |
| `internal/keys` | key combinations |
| `internal/library` | reads all mods, finds conflicts |
| `internal/app` | preview, save, undo |
| `internal/store` | settings, presets, history, backups |
| `internal/gamebanana` | reads GameBanana, downloads files |
| `internal/unpack` | takes mods out of archives safely |
| `internal/xxmi` | installs and starts XXMI, copies mods into it |
| `internal/update` | finds new versions on GitHub and puts them in place of the old one |
| `internal/server`, `web` | the window |

The licenses of the libraries inside the app are in [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).
