# CLAUDE.md – TLR-Win

Kontext für Claude. Eigentümer: Ralf Kleinjung (Ralle's ROTAX FAQ, kleinjung.de/rotax). Antworten bitte auf Deutsch.

## Was ist das?
Windows-Nachbau des DOS-Programms **TLR 4.6** (Kommunikationsprogramm für die Rotax-914-TCU).
Das Original braucht einen Dongle, den es nicht mehr gibt. TLR-Win spricht das TCU-Protokoll selbst über
einen COM-Port und zeigt die Oberfläche im Browser (Edge/Chrome im App-Fenster).
Funktionen: Live-Monitor mit Rundinstrumenten, CSV-Aufzeichnung, Drosselklappen-Kalibrierung (THROTTLE),
TCU-Speicher/EEPROM lesen, Protokoll als PDF, Demo-Modus mit simulierter TCU.

## Aufbau (Go 1.23, Modul `tlrwin`)
- `main.go` – Einstieg, öffnet das Browserfenster.
- `core/protocol.go` – Rahmen, Prüfsumme, Escape; `core/serial_windows.go` – COM-Port (DCB, DTR/RTS).
- `core/app.go`, `core/server.go` – Programmlogik und HTTP-Endpunkte; `core/web/` – Oberfläche (HTML/JS/CSS, eingebettet).
- `core/eeprom.go`, `core/charts.go`, `core/pdf.go`, `core/sim.go` (+ `demo_eeprom.bin`).
- `core/lang/de.json`, `en.json` – Texte; ein `lang\`-Ordner neben der .exe überschreibt sie.
- `docs/TCU-Referenz.md` – **Protokoll-Referenz der TCU. Vor jeder Änderung am Protokoll-Code lesen.**
- `docs/BAUEN.txt` – Herkunft des Quellcodes und Build-Anleitung.

## Bauen
```
set GOOS=windows
set GOARCH=amd64
go build -trimpath -ldflags "-s -w" -o TLR-Win.exe .
```
Test ohne Fenster: `TLR-Win.exe --no-browser`. Daten landen im Ordner `Data` neben der .exe.
Einstellungen: `tlr_win.ini` neben der .exe (Vorlage: `tlr_win.beispiel.ini`).

## Stand (Nov. 2026)
- Quellcode wurde am 24.11.2026 aus der TLR-Win.exe plus vorhandenen Go-Dateien rekonstruiert (siehe docs/BAUEN.txt).
- Fertige .exe-Dateien gehören nicht ins Repo, sondern als „Release“ auf GitHub bzw. ins Download-Center kleinjung.de/downloads.

## Wichtig
- THROTTLE und EEPROM-Schreiben verändern die TCU eines Flugmotors – Änderungen nur mit größter Sorgfalt.
- Verwandte Projekte: Rotax914_Data_Logger (ESP32, gleiches Protokoll), 914-Log-Analyse (liest die TLR-Win-CSV).
