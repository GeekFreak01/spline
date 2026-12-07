# Spline для ИИ-агентов / Spline for AI agents

[Русский](#русский) · [English](#english)

## Русский

У Spline есть режим `spline mcp`: агент (Claude Code, Claude Desktop и другие программы с поддержкой MCP) запускает Spline сам и работает со шрифтами через инструменты. Он создаёт и открывает файлы `.sp`, рисует буквы SVG-путями, ставит отступы и кернинг, смотрит на результат картинкой, сохраняет `.sp` и собирает TTF, OTF, WOFF2.

Работать можно двумя способами:
- **С файлами**, без окна: сохранённый файл потом открывается в Spline как обычно.
- **В открытом окне**: агент подключается к запущенному Spline (`window_list`, `window_connect`), и каждая его правка сразу видна в окне. Правки агента — обычные шаги истории, Ctrl+Z их отменяет. `font_save` сохраняет файл окна.

### Подключение

Путь к программе после установки: `%LOCALAPPDATA%\Programs\Spline\spline.exe`. На macOS и Linux — путь к скачанному файлу `spline-…`.

**Claude Code:**

```powershell
claude mcp add spline -- "$env:LOCALAPPDATA\Programs\Spline\spline.exe" mcp
```

**Claude Desktop** (`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "spline": { "command": "C:\\Users\\ИМЯ\\AppData\\Local\\Programs\\Spline\\spline.exe", "args": ["mcp"] }
  }
}
```

После этого можно просить: «Создай шрифт в D:\Fonts\Mine.sp, нарисуй H, O, n, o в гротескном стиле, подбери отступы и сохрани TTF».

### Инструменты

| Инструмент | Что делает |
|---|---|
| `font_new` | новый шрифт (сразу пишется на диск) |
| `font_open` | открыть `.sp` |
| `font_summary` | метрики и список букв: ширина, нарисована ли |
| `font_info_set` | название, начертание, высоты |
| `glyph_add` | добавить буквы по символам |
| `glyph_get` | контур буквы как SVG-путь, ширина, отступы |
| `glyph_draw` | нарисовать букву SVG-путём (заменить или добавить), сразу задать отступы |
| `glyph_metrics` | левый/правый отступ или ширина |
| `glyph_clear` | убрать контур |
| `kerning_set`, `kerning_list` | кернинг пар и групп (`@имя`) |
| `render` | картинка PNG с текстом этим шрифтом, по желанию с линиями шрифта |
| `font_save` | сохранить `.sp` |
| `font_export` | собрать TTF, OTF, WOFF2 или WOFF |
| `window_list` | открытые окна Spline и их файлы |
| `window_connect` | работать в открытом окне: правки сразу видны там |
| `window_disconnect` | вернуться к работе с файлами |

Координаты — единицы шрифта, ось y направлена вверх: базовая линия y = 0. Направления контуров (внешний и дырка) исправляются сами. Закреплённые в Spline буквы агент не меняет. Поля файла, о которых режим не знает (заметки, снимки, мастера, направляющие), сохраняются как есть. В шрифте с мастерами меняется только основной мастер.

**Как агент находит окно.** Каждое открытое окно оставляет в папке настроек пользователя (`%APPDATA%\Spline\live`) записку с портом и случайным ключом. Сервер Spline слушает только `127.0.0.1` и без этого ключа команды агента не принимает. В окне, где правится другой мастер или умная деталь, правки агента отклоняются, пока не вернётесь к основному мастеру.

## English

Spline has a `spline mcp` mode: an agent (Claude Code, Claude Desktop and other MCP clients) starts Spline itself and works with fonts through tools. It creates and opens `.sp` files, draws glyphs with SVG paths, sets sidebearings and kerning, looks at the result as a picture, saves `.sp` and builds TTF, OTF, WOFF2.

Two ways to work:
- **On files**, no window: the saved file opens in Spline as usual.
- **In an open window**: the agent connects to a running Spline (`window_list`, `window_connect`) and every edit shows there at once. The agent's edits are ordinary undo steps (Ctrl+Z). `font_save` saves the window's file.

### Connecting

The installed program is `%LOCALAPPDATA%\Programs\Spline\spline.exe`; on macOS and Linux use the downloaded `spline-…` file.

**Claude Code:**

```powershell
claude mcp add spline -- "$env:LOCALAPPDATA\Programs\Spline\spline.exe" mcp
```

**Claude Desktop** (`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "spline": { "command": "C:\\Users\\NAME\\AppData\\Local\\Programs\\Spline\\spline.exe", "args": ["mcp"] }
  }
}
```

### Tools

`font_new`, `font_open`, `font_summary`, `font_info_set`, `glyph_add`, `glyph_get`, `glyph_draw`, `glyph_metrics`, `glyph_clear`, `kerning_set`, `kerning_list`, `render`, `font_save`, `font_export`, `window_list`, `window_connect`, `window_disconnect` — see the table above.

Coordinates are font units with y going up (baseline y = 0). Contour directions are fixed automatically. Glyphs locked in Spline are left alone. File fields this mode does not know (notes, snapshots, masters, guides) are kept as they are. In a font with masters only the default master changes.

**How the agent finds a window.** Each open window leaves a note with its port and a random key in the user's settings folder (`%APPDATA%\Spline\live`). The Spline server listens on `127.0.0.1` only and refuses agent commands without that key. While another master or a smart part is being edited in the window, the agent's edits are refused until the default master is back.
