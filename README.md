# TLR-Win

Kommunikationsprogramm für die **Turbo Control Unit (TCU) des Rotax 914** –
ein Nachbau des DOS-Programms **TLR 4.6** für Windows und Linux, geschrieben in Go.
Es kommuniziert über eine serielle RS-232-Verbindung (4800 Baud, 8N2) mit der TCU.

© R. Kleinjung · <https://kleinjung.de/rotax/doku.php?id=start>

## Funktionen

- **MONITOR** – Live-Daten der TCU als Rundinstrumente (Drehzahl, Ladedruck, Drosselklappe, Servo, Airbox-Temperatur), CSV-Aufzeichnung
- **CFG/DAT** – Speicher auslesen (READ_DATA), anzeigen (VIEW_DATA), als PDF (PRINT_DATA), SETUP und CALIBRATE
- **THROTTLE** – Drosselklappen-Kalibrierung wie in TLR 4.6
- **GRAPHS** – Diagramme aus Aufzeichnungen
- **ANALYSE** *(in Arbeit)* – Auswertung lokaler Logfiles mit Kennwerten, Instrumenten (inkl. Höhenprofil) und Diagrammen
- **Ein einzelnes Programm** ohne Installation; Oberfläche in Deutsch oder Englisch (Browser-UI, lokaler Webserver)

## Aufbau

| Pfad | Inhalt |
|------|--------|
| `main.go`, `core/` | gemeinsamer Go-Quellcode (baut Windows **und** Linux) |
| `core/serial_windows.go` | serielle Schnittstelle Windows (Win32 API) |
| `core/serial_linux.go` | serielle Schnittstelle Linux (termios, DTR/RTS) |
| `core/web/`, `core/lang/` | eingebettete Weboberfläche und Sprachdateien |
| `dist/windows/TLR-Win.exe` | fertiges Windows-Programm |
| `dist/linux/TLR-Win` | fertiges Linux-Programm |
| `dist/manual_*.pdf` | Handbücher (DE/EN) |

Es ist **ein** Quellcode für beide Plattformen – Go wählt die passende serielle
Schnittstelle über Build-Tags automatisch aus.

## Selbst bauen

Voraussetzung: Go (≥ 1.21).

```bash
# Windows
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/windows/TLR-Win.exe .

# Linux
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/linux/TLR-Win .
```

## Starten

- Programm starten – es öffnet die Bedienoberfläche im Browser; ein kleines Konsolenfenster bleibt im Hintergrund offen.
- Oben rechts den COM-Anschluss wählen (oder **TCU suchen**) und **Verbinden**. Zum Ausprobieren ohne TCU: **DEMO**.
- Alle Daten liegen im Ordner `Data` neben dem Programm.

**Linux:** Der Benutzer muss Mitglied der Gruppe `dialout` sein
(`sudo usermod -aG dialout $USER`, danach neu anmelden). Zur Fehlersuche an der
seriellen Verbindung: `TLR_DEBUG=1 ./TLR-Win` protokolliert die gesendeten/empfangenen
Frames als Hex im Terminal.

## Lizenz

Kostenlos nutzbar; unveränderte, kostenlose Weitergabe erlaubt, sofern der
Copyright-Hinweis erhalten bleibt. Verändern, Verkaufen oder entgeltliches
Verbreiten ist nicht gestattet. Keine Gewährleistung; Nutzung auf eigene Verantwortung.
Bei Arbeiten an Luftfahrtgerät die einschlägigen Vorschriften und die Vorgaben des
Herstellers beachten.
