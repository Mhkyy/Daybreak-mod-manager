# Daybreak Mod Manager

Unofficial mod manager and guide for **[Daybreak](https://www.nexusmods.com/eldenringnightreign/mods/578)**, the [Elden Ring Nightreign](https://store.steampowered.com/app/2622380/ELDEN_RING_NIGHTREIGN/) overhaul. Windows, in English and French.

**[Download the latest version](https://github.com/Mhkyy/Daybreak-mod-manager/releases/latest/download/Daybreak-Mod-Manager.exe)** | [Website](https://mhkyy.github.io/Daybreak-mod-manager/) | [Changelog](CHANGELOG.md) | [Français](README.fr.md)

![The Mods page](docs/mods.jpg)

## What it does

- **Mods, one switch each**: give up when downed, final boss weaknesses, zone countdown, every boss on the map, your own music and more.
- **Boss choice**: turn each of Daybreak's bosses on or off, and set the Nightlords and maps of Deep of Night.
- **Playing together**: one code gives your friends the same settings, and four letters tell you if you are ready.
- **Appearance**: seven looks, or your own picture. The backgrounds are cut from your own copy of Daybreak: none is included here.
- **Builds**: suggestions made from the relics you own, and how to play them.
- **Guide**: what each passive really boosts, bosses, progress, Deep of Night Depth by Depth.
- **Saves**: copies of your Daybreak save, to restore if needed.

## Install

1. Install [Daybreak 2.1.9](https://www.nexusmods.com/eldenringnightreign/mods/578) and check that it starts.
2. Put `Daybreak-Mod-Manager.exe` in the Daybreak folder, next to `mod`, `dll` and `tools`.
3. Open it. Windows may show a warning the first time, because the program has no Microsoft certificate.

The manager tells you when a new version is out and installs it in one click. Daybreak's files and the game's files are never modified. The optional live camera changes values in the running game's memory, and closing the game undoes it. Your save only changes when you ask for it, with the game closed, after a copy.

Some mods have not been verified in game yet: it says so under their name.

## Written by an AI

All of the code was written by Claude, the AI made by Anthropic. The person who publishes it did not write any of it. The project is not made or endorsed by Anthropic.

## Build it yourself

You need [Go](https://go.dev) 1.25 or newer. No game file is included or required to build.

```
cd src
go build -trimpath -ldflags "-s -w -H windowsgui" -o Daybreak-Mod-Manager.exe .
```

- The interface is one file, `src/index.html`, written in French. The English text is in `src/en.txt`: one line per sentence, easy to correct.
- Updates are signed. To publish your own version, make your own ed25519 key, put the public half in `updateKey` (`src/update.go`), and set your repository with `-X main.updateRepo=name/repository`. `src/outil` signs a release.
- The tests read the real files: set `TEST_DAYBREAK` (Daybreak folder), `TEST_GAME` (game folder) and `TEST_SAVE` (a save).

## License

[MIT](LICENSE): anyone can use it, change it and share it. Third-party parts are listed in [THIRD_PARTY.txt](THIRD_PARTY.txt).

Fan project, not affiliated with FromSoftware, Bandai Namco or Team Daybreak. Daybreak and the game are not included. Attack names were identified with [Smithbox](https://github.com/vawser/Smithbox).
