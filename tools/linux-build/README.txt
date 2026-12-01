golem — MUD client (Linux x86-64)
=================================

Run it
------
    ./golem

golem keeps everything next to the executable: settings, characters, scripts/,
logs/ and maps/. Keep this folder somewhere you can write to (your home
directory is fine) and move it as one piece.

Requirements
------------
golem uses the system GTK 3 and WebKitGTK 4.1 libraries. Most desktops already
have them. If golem will not start, install them with one command:

    Linux Mint / Ubuntu / Debian:
        sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0

    Arch / Manjaro / EndeavourOS:
        sudo pacman -S gtk3 webkit2gtk-4.1

    Fedora:
        sudo dnf install gtk3 webkit2gtk4.1

Works on Linux Mint 21 and newer, Ubuntu 22.04 and newer, Debian 12 and newer,
and current Arch.

Scripting is documented in SCRIPTING.md.
