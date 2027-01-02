# ModPita

**A Windows app that finds a Minecraft: Java Edition version that suits all your mods, then installs them together.**

Choose the mods you want. Yellow columns show the versions and loaders that have every one of them. One button installs the mods, the mods they need, and the loader.

[日本語](README.md)

> **NOT AN OFFICIAL MINECRAFT PRODUCT. NOT APPROVED BY OR ASSOCIATED WITH MOJANG OR MICROSOFT.**
> The author, みすみ。 (Misumi), is responsible for this app.

![ModPita showing chosen mods and the versions that support them](docs/screenshot-en.png)

(Download counts in the picture are sample data.)

## Features

- Compare versions and loaders for all your chosen mods in one table
- Install required mods and Fabric, NeoForge or Forge automatically
- Browse by category, including shaders, performance, technology and magic
- Search Modrinth and GitHub in the app, or import files and ZIPs from other sites
- Check for missing or duplicate mods, and read crash logs for likely causes
- Share a setup with friends as one file

Available in Japanese, English, Korean and Simplified Chinese.

## Requirements

- Windows 10 or 11 (64-bit)
- Minecraft: Java Edition and the official launcher, started at least once

## How to use

1. Download `ModPita-windows.zip` from [Releases](../../releases) and extract it
2. Close the official launcher, then open `ModPita.exe`
3. Choose your mods, pick a yellow column, and press "Install everything"
4. Press "Play" and start the game from the official launcher

**If you see "Windows protected your PC"**: the app is not signed yet. If you got it from this page, choose "More info", then "Run anyway". It may not open on Windows 11 PCs with Smart App Control turned on. We don't recommend turning that feature off just for this app.

## Good to know

- This is a preview. Back up worlds you care about.
- Each setup has its own worlds and settings, separate from your existing game.
- Mods are programs. ModPita does not scan for viruses, so install only from authors you trust.
- Mods belong to their authors. None are included in this app.

## Update

Click "Update the app" at the bottom left, then "Update" if a new version is available. The app replaces itself and reopens in the same window. Your setups and worlds are kept. It checks only when you click, and never updates by itself.

Versions up to 0.9.4 don't have this button. Close the app and replace `ModPita.exe` once with the one from [Releases](../../releases).

## Uninstall

Open each setup and click "Put this setup away" at the top right. Then close the app and delete `ModPita.exe` and `%APPDATA%\ModPita`. This also deletes the worlds in that folder.

## Contact

Open an [issue](../../issues) or write to modpita.support@proton.me. Privacy details are in [PRIVACY.md](PRIVACY.md).

## License

[GPL-3.0](LICENSE). Copyright (C) 2026-2027 みすみ。 No warranty.
