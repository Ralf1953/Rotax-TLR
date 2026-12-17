# Rotax 914 TCU – Protokoll-Referenz (TLR46 / ROTAX99)

Arbeitsgrundlage für TLR-Win, TCU-914 (ESP32) und weitere Werkzeuge.
Stand: 24.10.2026 · Ralf Kleinjung

**Quellen:** TLR46.EXE (DOS) · serielle Mitschnitte von TLR 4.6 und BUDS 4.1.0 (u. a. BUDS-Log vom 18.10.2026, Dongle-Mitschnitte vom 20.10.2026) · Analyse der Implementierung in TLR-Win (Go, Paket `tlrwin/core`).
**Kennzeichnung:** Gesicherte Angaben sind ohne Zusatz. Angaben, die nur aus *einem* Mitschnitt stammen oder abgeleitet sind, sind mit *(abgeleitet)* markiert. Ungeklärtes steht in Abschnitt 9.

---

## 1. Kurzüberblick

| Punkt | Wert |
|---|---|
| Schnittstelle | RS-232, SubD9 |
| Parameter | **4800 Baud, 8 Datenbits, keine Parität, 2 Stoppbits (8N2)**, kein Handshake |
| Rahmen | `01` · Befehl · Daten · Prüfsumme · `02` |
| Prüfsumme | Summe (Befehl + Daten) & 0xFF, über die *unmaskierten* Bytes |
| Escape | `00`, `01`, `02` innerhalb des Rahmens werden als `00 xx` gesendet (auch die Prüfsumme) |
| Antworten | `41` 'A' + Daten = OK · `4E` 'N' = abgelehnt |
| Zahlen | Little Endian; int16 / uint16 / uint32 |
| Kennung der TCU | Version `"TLR46   "` (Konstante 37), Datensatz `"ROTAX99 "` (Konstante 28) |
| EEPROM | 4 KB (0x000–0xFFF) |

---

## 2. Hardware und Übertragungsparameter

### 2.1 Anschluss
- RS-232 über das Rotax-Kabel mit SubD9-Stecker.
- Am TCU-Kabel liegen **Pin 5 = GND** und **Pin 6 = +12 V** (Versorgung z. B. für das ESP32-Modul TCU-914).
- Original-Port-String in TLR46.EXE: `"com1:4800,n,8,2,cs,ds,rs,cd"` → CTS/DSR/CD werden nicht ausgewertet.

### 2.2 Port-Einstellungen
| Parameter | Wert | Bemerkung |
|---|---|---|
| Baudrate | 4800 | |
| Datenbits | 8 | |
| Parität | keine | |
| Stoppbits | 2 | |
| Handshake | keiner | kein RTS/CTS, kein XON/XOFF |
| DTR / RTS | dauerhaft **ein** | so in TLR-Win gesetzt (DCB fDtrControl/fRtsControl = ENABLE) |
| Puffer | 4096 Byte Ein-/Ausgang | TLR-Win `SetupComm` |

### 2.3 Zeitverhalten (wie in TLR-Win umgesetzt, bewährt)
| Situation | Wert |
|---|---|
| Timeout pro Anfrage (bis vollständiger Antwortrahmen) | 1 s |
| Wiederholungen bei Timeout / Rahmenfehler | 2 (also bis zu 3 Versuche), 100 ms Pause dazwischen |
| Antwort 'N' auf Lesebefehl | gilt als Fehler, keine automatische Wiederholung |
| Antwort 'N' auf `F` (EEPROM schreiben) | TCU ist beschäftigt: 1 s warten, Port schließen, 300 ms, Port neu öffnen, 200 ms, dann erneut schreiben (laut TLR 4.6: Wiederholung nach ca. 1–5 s) |
| Nach `x` (Neustart) | TCU antwortet nicht. Ca. 4 s warten; TLR-Win prüft danach alle 0,5 s mit `r 37` (max. 10 Versuche), ob die TCU wieder antwortet |
| Monitor-Abfrage `P` | Standard alle 0,1 s (tlr_win.ini: `poll_interval`) |
| Windows-COMMTIMEOUTS (TLR-Win) | ReadInterval = MAXDWORD, ReadTotalMultiplier = MAXDWORD, ReadTotalConstant = 50 ms, WriteTotalConstant = 2000 ms |

---

## 3. Rahmenaufbau

```
01 | CMD | DATEN ... | CS | 02
CS = (CMD + Summe aller Datenbytes) & 0xFF      (vor dem Maskieren berechnet)
```

**Escape-Regel (Senden und Empfangen):** Jedes Byte `00`, `01` oder `02` zwischen Start- und Endbyte – auch die Prüfsumme – wird als `00` gefolgt vom Byte gesendet:
`00` → `00 00` · `01` → `00 01` · `02` → `00 02`.
Beim Empfang: `00` bedeutet „nächstes Byte wörtlich übernehmen“.

**Antwortrahmen:** gleicher Aufbau, erstes Nutzbyte ist `41` 'A' (OK, danach die Daten) oder `4E` 'N' (abgelehnt).

### 3.1 Beispiel 1 – Motornummer 4420100 schreiben (BUDS-Mitschnitt)
```
Leitung:   01 46 16 00 00 05 04 72 43 00 00 0E 28 02
entmaskt:  01 46 | 16 00 | 05 | 04 72 43 00 0E | 28 | 02
           Start F   Adr    Len  Daten (4+1)     CS   Ende
```
- Adresse 0x0016, Länge 5 = 4 Byte Motornummer (0x00437204 = 4420100) + 1 Prüfbyte.
- Prüfbyte = (04+72+43+00 + 0x55) & 0xFF = 0x10E → `0E`.
- Rahmen-CS = 46+16+00+05+04+72+43+00+0E = 0x128 → `28`.

### 3.2 Beispiel 2 – Betriebsstunden 25,0 h schreiben
```
Leitung:   01 46 20 00 00 07 20 AA 44 00 00 00 00 00 00 63 DE 02
entmaskt:  F | 20 00 | 07 | 20 AA 44 00 | 00 00 | 63 | CS DE
```
- 0x0044AA20 = 4 500 000 Zählerschritte × 20 ms = 25,0 h; danach uint16 (unbekannt, hier 0); Prüfbyte 0x63.
- Dieselben 7 Bytes werden anschließend an 0x0040 geschrieben (Kopie).

---

## 4. Befehlsübersicht

| Zeichen | Hex | Anfrage (nach dem Befehlsbyte) | Antwort | Beschreibung |
|---|---|---|---|---|
| `r` | 72 | id(1) · offs(2) · len(2) | 'A' + len Bytes | **Konstante lesen** (Version, Datensatz, Kalibrierwerte) |
| `R` | 52 | id(1) · offs(2) · len(2) | 'A' + len Bytes | **Laufzeitwert (RAM) lesen**, z. B. Drosselklappen-AD |
| `E` | 45 | addr(2) · len(1) | 'A' + len Bytes | **EEPROM lesen** (TLR: 32-Byte-Blöcke) |
| `F` | 46 | addr(2) · len(1) · Daten | 'A' / 'N' | **EEPROM schreiben**. 'N' = beschäftigt → später wiederholen (2.3) |
| `P` | 50 | – | 'A' + 7 × int16 | **Live-Daten** (Monitor), siehe 6 |
| `k` | 6B | `'T'` (0x54) · offset(2) · range(2) | 'A' | **Drosselklappen-Kalibrierung speichern** (THROTTLE) |
| `x` | 78 | – | keine | **TCU-Neustart**, danach ca. 4 s warten |

Antwortbytes: `41` 'A' = OK · `4E` 'N' = abgelehnt/beschäftigt.

---

## 5. Kennungen für `r` und `R`

### 5.1 Konstanten (`r`)
| id | Länge | Inhalt | Typ |
|---|---|---|---|
| 37 | 8 | Version `"TLR46   "` – **vor jeder Operation prüfen** | ASCII |
| 28 | 2 × 4 | Datensatz `"ROTAX99 "` (gelesen als offs 0 und offs 4, je 4 Byte) | ASCII |
| 08 | 2 | Drosselklappe OFFSET | int16 |
| 09 | 2 | Drosselklappe RANGE | int16 |
| 0A | 2 | Servo OFFSET | int16 |
| 0B | 2 | Servo RANGE | int16 |
| 32 | 2 | Airbox-Drucksensor Parameter A | int16 |
| 33 | 2 | Airbox-Drucksensor Parameter B | int16 |
| 34 | 2 | Umgebungsdrucksensor Parameter A | int16 |
| 35 | 2 | Umgebungsdrucksensor Parameter B | int16 |

Referenzwerte aus einem Mitschnitt *(abgeleitet)*: Servo OFFSET 60, Servo RANGE 900, Airbox A/B 12219/250 – stimmen mit dem Handbuch überein.

### 5.2 Laufzeitwerte (`R`)
| id | Länge | Inhalt |
|---|---|---|
| 1E | 2 | Drosselklappen-Potentiometer, AD-Wert 0…1023 |

---

## 6. Live-Daten (`P`)

Antwort: 'A' + 7 × int16, in dieser Reihenfolge:

| Wort | Inhalt | Einheit / Skalierung |
|---|---|---|
| 1 | Motordrehzahl | 1/min |
| 2 | Last / Drosselklappenstellung | 0,01 % |
| 3 | Umgebungsdruck * | hPa |
| 4 | Airbox-Druck * | hPa |
| 5 | Soll-Airbox-Druck | hPa |
| 6 | Servo-Position | 0,1 % |
| 7 | Airbox-Temperatur | 0,1 °C |

\* Reihenfolge wie in der TLR-Logdatei. BUDS zeigt Wort 3 und 4 vertauscht an; in TLR-Win umschaltbar über `tlr_win.ini`: `pressure_order = ambient_first | airbox_first`.

Abgeleitete Anzeigen in TLR-Win: Propellerdrehzahl = Motordrehzahl / 2,43; inHg = hPa × 0,0295299831.

---

## 7. EEPROM-Aufbau (4 KB)

**Prüfbyte** (für jeden Block mit Prüfbyte): `(Summe der Datenbytes + 0x55) & 0xFF`.

| Adresse | Länge | Inhalt | Prüfbyte |
|---|---|---|---|
| 000 | 2 | Block-Prüfsumme, **pflegt die TCU selbst – nie schreiben** | – |
| 002 | 4 | Airbox-Sensor A, B (int16) | 006 |
| 007 | 4 | Umgebungsdruck-Sensor A, B (int16) | 00B |
| 00C | 4 | Servo OFFSET, RANGE (int16) | 010 |
| 011 | 4 | Drosselklappe OFFSET, RANGE (int16) | 015 |
| 016 | 4 | Motornummer (uint32, 1–7 Ziffern) | 01A |
| 020 | 6 | Betriebsstunden uint32 (20-ms-Schritte, 180 000 = 1 h) + uint16 (Bedeutung unbekannt) | 026 |
| 040 | 7 | Kopie von 020–026 | 046 |
| 080 | 24 | Lifetime-Maxima: SPEED, AIRBOX_PRESS, AIRBOX_TEMP (0,1 °C), BOOST (0,1 %/h); je Wert uint16 + Zeitpunkt uint32 | 098 |
| 0A0 | | Kopie von 080 | |
| 0C0 | 22 | Alarme: 3 × (Anzahl uint16 + Alarmzeit uint32), Boost-Zeit uint32 | 0D6 |
| 0E0 | | Kopie von 0C0 | |
| 100 | 20 × 32 | Intervallspeicher (1-Minuten-Maxima) | je Datensatz |
| 380 | 100 × 32 | Alarmspeicher | je Datensatz |

Kalibrierwerte (002–015) und Motornummer (016) liegen **vor** 0x020. Deshalb bleibt die Kalibrierung beim „Datenspeicher löschen“ (0x020–0xFFF) erhalten.

### 7.1 Datensatz Intervall-/Alarmspeicher (32 Byte)
| Offset | Typ | Inhalt |
|---|---|---|
| 00 | uint16 | Modus: 2 = „1“, 1 = „0“ (= laufende Minute) |
| 02 | uint32 | Zeitpunkt (Betriebszeit, 20-ms-Schritte) |
| 06–15 | 8 × uint16 | Kanäle 1–8 (s. u.) |
| 16 | 1 | frei |
| 17 | 1 | Prüfbyte über 00..16 |

Kanäle: 1 Drehzahl · 2 Last (0,01 %) · 3 Umgebungsdruck (hPa) · 4 Airbox-Druck (hPa) · 5 Temperatur (0,1 °C) · 6 Servo (0,1 %) · 7 reserviert · 8 Boost-Zeit (s)

---

## 8. Abläufe

### 8.1 Verbinden
1. Port öffnen (2.2).
2. `r 37 00 00 08 00` → `"TLR46   "` prüfen. Keine Antwort → „TCU antwortet nicht“.
3. `r 28` mit offs 0 und offs 4, je 4 Byte → `"ROTAX99 "`.

### 8.2 MONITOR
- Zyklisch `P` (Standard alle 0,1 s), 7 Werte dekodieren (6). Als veraltet gelten Daten nach > 2,5 s ohne Antwort.
- CSV-Aufzeichnung optional (`log_interval`, `log_max_lines` in tlr_win.ini).

### 8.3 READ_DATA (EEPROM komplett auslesen)
- `r 37` prüfen, dann `E addr 20` für addr = 0x000, 0x020, … 0xFE0 (128 Anfragen à 32 Byte), Dauer ca. 20 s.
- Auswerten nach 7 / 7.1.

### 8.4 THROTTLE (Drosselklappe kalibrieren, wie TLR 4.6)
1. `r 37` prüfen.
2. Drosselklappe ganz schließen → `R 1E` lesen = Leerlauf (idle).
3. Ganz öffnen → `R 1E` lesen = Vollgas (full).
4. RANGE = full − idle; TLR verlangt RANGE ≥ 100, sonst „THROTTLE RANGE OUT OF LIMITS“.
5. `k 'T' offset(2)=idle range(2)=RANGE` senden.
6. Kontrolle: `r 08` / `r 09` zurücklesen; im MONITOR geschlossen 0 % (max. +3 %), ganz offen 115 % (max. −2 %).

### 8.5 SETUP (Motornummer und Betriebsstunden, wie BUDS)
1. `r 37` prüfen; Blöcke 0x000 und 0x020 lesen (Istwerte).
2. Optional zuerst **Datenspeicher löschen**: 0x020–0xFFF mit Nullen beschreiben (TLR-Win: `F` in 32-Byte-Blöcken; BUDS genauso, Dauer ca. 1 min).
3. `F 0020 07` + Stunden uint32 + uint16 + Prüfbyte.
4. `F 0040 07` + dieselben 7 Bytes (Kopie).
5. `F 0016 05` + Motornummer uint32 + Prüfbyte.
6. `x` → Neustart, warten (2.3), Werte zurücklesen und vergleichen.

### 8.6 CALIBRATE (alle Kalibrierwerte)
1. `r 37` prüfen; Istwerte per `r 08…0B, 32…35` lesen.
2. Für jede geänderte Gruppe ein `F` mit 4 Datenbytes + Prüfbyte (Länge 5):
   - `F 0002 05` Airbox A, B
   - `F 0007 05` Umgebung A, B
   - `F 000C 05` Servo OFFSET, RANGE
   - `F 0011 05` Drosselklappe OFFSET, RANGE (alternativ geführt über 8.4)
3. `x` → Neustart, warten, alle Werte zurücklesen und mit den Sollwerten vergleichen.

---

## 9. Offene Punkte

1. **Block-Prüfsumme 0x000:** Algorithmus unbekannt; wird von der TCU selbst gepflegt (im Mitschnitt `11 5F` → `B1 CF` nach Schreiben). Nie selbst schreiben.
2. **uint16 bei 0x024:** Bedeutung unbekannt (bisher 0).
3. **Kanal 7** im Intervall-/Alarmdatensatz: reserviert, Bedeutung unbekannt.
4. **Challenge-Response beim Einschalten (Dongle):** Die TCU sendet beim Start eine 2-Byte-Challenge, BUDS antwortet mit 3 Byte. Eigene Leitungskodierung mit Startmarke `00` und Symbolen `9E`=00, `CF`=01, `DE`=10, `EF`=11 (je 2 Bit). Der Algorithmus ist nicht bekannt (liegt in BudsGUI.exe). Ob und für welche Schreibbefehle diese Freischaltung nötig ist, ist noch nicht abschließend geklärt. Lesen (r, R, E, P) funktioniert ohne.
5. Gültige Wertebereiche der Kalibrierparameter: außer RANGE ≥ 100 für die Drosselklappe nicht dokumentiert. Standardwerte siehe TLR-Win (Spalte „Standard“ in CALIBRATE) und Handbuch.

---

## 10. Hinweis
Schreibbefehle (`F`, `k`, `x`) verändern die Steuerung eines Flugmotors. Vor jedem Schreiben die Daten mit READ_DATA sichern. Neue Implementierungen zuerst an der Testumgebung prüfen. Bei Arbeiten am Luftfahrzeug gelten die Vorschriften und Vorgaben des Herstellers.
