# Spline для ИИ-агентов / Spline for AI agents

[Русский](#русский) · [English](#english)

## Русский

У Spline есть режим `spline mcp`: агент (Claude Code, Claude Desktop и другие программы с поддержкой MCP) запускает Spline сам и работает со шрифтами через инструменты. Он создаёт и открывает файлы `.sp`, рисует буквы SVG-путями, ставит отступы и кернинг, смотрит на результат картинкой, сохраняет `.sp` и собирает TTF, OTF, WOFF2. Окно при этом не нужно, а сохранённый файл открывается в Spline как обычно.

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

Координаты — единицы шрифта, ось y направлена вверх: базовая линия y = 0. Направления контуров (внешний и дырка) исправляются сами. Закреплённые в Spline буквы агент не меняет. Поля файла, о которых режим не знает (заметки, снимки, мастера, направляющие), сохраняются как есть. В шрифте с мастерами меняется только основной мастер.

Следующий шаг: подключение агента к открытому окну Spline, чтобы правки было видно сразу.

## English

Spline has a `spline mcp` mode: an agent (Claude Code, Claude Desktop and other MCP clients) starts Spline itself and works with fonts through tools. It creates and opens `.sp` files, draws glyphs with SVG paths, sets sidebearings and kerning, looks at the result as a picture, saves `.sp` and builds TTF, OTF, WOFF2. No window is needed, and the saved file opens in Spline as usual.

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

`font_new`, `font_open`, `font_summary`, `font_info_set`, `glyph_add`, `glyph_get`, `glyph_draw`, `glyph_metrics`, `glyph_clear`, `kerning_set`, `kerning_list`, `render`, `font_save`, `font_export` — see the table above.

Coordinates are font units with y going up (baseline y = 0). Contour directions are fixed automatically. Glyphs locked in Spline are left alone. File fields this mode does not know (notes, snapshots, masters, guides) are kept as they are. In a font with masters only the default master changes.

Next step: connecting the agent to an open Spline window so edits show up live.
