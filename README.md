# mcp-telegram

[![MCP Server](https://img.shields.io/badge/MCP-Server-blue)](https://modelcontextprotocol.io)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Servidor [MCP](https://modelcontextprotocol.io) que conecta asistentes de IA como Claude con tu **cuenta real de Telegram** mediante la User API (MTProto). No es un bot: Claude lee y envía mensajes como si fueras tú.

Está hecho con [gotd/td](https://github.com/gotd/td) (capa 237 de la API de Telegram) y el [SDK oficial de MCP para Go](https://github.com/modelcontextprotocol/go-sdk).

> **Términos de servicio de la API de Telegram**: este proyecto usa la User API de Telegram. Debes obtener tus propios `api_id` y `api_hash` en [my.telegram.org](https://my.telegram.org) y cumplir los [términos de servicio de la API](https://core.telegram.org/api/terms). El mal uso de la User API (spam, envíos masivos, scraping) puede causar el bloqueo de tu cuenta. Eres el único responsable del uso que le des a esta herramienta.

Este repositorio es un fork de [Prgebish/mcp-telegram](https://github.com/Prgebish/mcp-telegram) con más herramientas. Para usarlas hay que [compilarlo desde el código](#instalación).

## Contenido

- [Herramientas](#herramientas)
- [Qué puedes hacer](#qué-puedes-hacer)
- [Comparación con chaindead/telegram-mcp](#comparación-con-chaindeadtelegram-mcp)
- [Inicio rápido](#inicio-rápido)
- [Configuración del cliente](#configuración-del-cliente)
- [Servidor remoto](#servidor-remoto)
- [Referencia de configuración](#referencia-de-configuración)
- [Seguridad](#seguridad)

---

## Herramientas

### Leer

| Herramienta | Qué hace | Permiso |
|-------------|----------|---------|
| `tg_me` | Muestra los datos de la cuenta conectada | — |
| `tg_dialogs` | Lista los chats incluidos en la lista blanca, con sus mensajes sin leer y la fecha del último mensaje | — |
| `tg_history` | Lee el historial de un chat o de un tema de foro, con paginación, filtro por fechas y descarga de archivos | `read` |
| `tg_message` | Lee un mensaje completo, incluidos los mensajes enriquecidos largos que el historial recorta, y muestra su foto | `read` |
| `tg_read_file` | Lee el PDF, Word, Excel, audio o video de un mensaje: texto, tablas, páginas escaneadas, transcripción y fotogramas | `read`; para transcribir archivos que no son notas de voz, también `send` y `delete` en Mensajes guardados |
| `tg_search` | Busca mensajes en un chat por texto o por tipo de contenido, con filtro opcional por remitente o tema | `read` |
| `tg_search_global` | Busca por texto o por tipo de contenido en todos los chats con permiso de lectura, o solo en privados, grupos o canales | `read` |
| `tg_topics` | Lista los temas de un grupo con foro | `read` |
| `tg_members` | Lista los miembros de un grupo o canal, con su rol y etiqueta | `read` |
| `tg_scheduled` | Lista tus mensajes programados en un chat | `read` |
| `tg_communities` | Lista tus comunidades y sus grupos y canales | `read` |
| `tg_feed` | Lee en un solo feed las publicaciones de los canales que sigues | `read` |

### Escribir y actuar

| Herramienta | Qué hace | Permiso |
|-------------|----------|---------|
| `tg_send` | Envía un mensaje, un archivo o un álbum; admite formato, respuestas, temas, programación y envío silencioso | `send` |
| `tg_forward` | Reenvía mensajes de un chat a otro | `read` en el origen y `send` en el destino |
| `tg_draft` | Guarda un borrador sin enviarlo | `draft` |
| `tg_mark_read` | Marca un chat como leído | `mark_read` |
| `tg_edit` | Edita el texto de un mensaje tuyo | `edit` |
| `tg_delete` | Borra mensajes o cancela mensajes programados | `delete` |
| `tg_react` | Pone o quita tu reacción a un mensaje | `react` |
| `tg_pin` | Fija o desfija un mensaje | `pin` |
| `tg_vote` | Vota en una encuesta o retira tu voto | `vote` |

### IA de Telegram

Estas herramientas procesan el texto o el audio en los servidores de Telegram y no publican nada en ningún chat.

| Herramienta | Qué hace | Permiso |
|-------------|----------|---------|
| `tg_transcribe` | Transcribe un mensaje de voz o de video | `read` |
| `tg_summarize` | Resume un mensaje largo | `read` |
| `tg_translate` | Traduce mensajes de un chat o un texto cualquiera | `read` para mensajes; ninguno para texto |
| `tg_compose` | Reescribe un texto: corrige, traduce, agrega emojis o cambia el tono | — |

Sin Telegram Premium, Telegram limita el uso de varias de estas funciones. Si una llamada falla por ese motivo, el error lo indica.

### Formatos de texto

`tg_send`, `tg_edit` y `tg_draft` aceptan el parámetro `format`:

| Valor | Resultado |
|-------|-----------|
| `plain` | Texto sin formato (valor por defecto) |
| `markdown` | Negrita, cursiva, código, enlaces, citas y menciones |
| `html` | Lo mismo, con las etiquetas HTML que admite Telegram |
| `rich` | Mensaje enriquecido a partir de Markdown, con títulos, listas, tablas y fórmulas. Requiere Telegram Premium y no sirve para pies de foto |

### Detalles útiles

- El historial describe encuestas, listas de tareas, historias, stickers y mensajes de servicio, además del texto y los archivos.
- Los archivos MP4 y MOV se envían como video y los GIF como animación.
- Un álbum admite entre 2 y 10 archivos. Las fotos y los videos se pueden mezclar; los documentos y los audios, no.
- En chats privados y grupos básicos, `tg_delete` borra solo tu copia, salvo que indiques `for_everyone`. En canales y supergrupos siempre se borra para todos.
- En tus Mensajes guardados, las reacciones requieren Telegram Premium.
- `tg_pin` no notifica a los miembros, salvo que indiques `notify`.
- `tg_search` y `tg_search_global` filtran por tipo con `kind`: `photo`, `video`, `document`, `audio`, `voice`, `link` o `gif`. Los PDF son `document`, y el texto también busca en los nombres de archivo.
- `tg_read_file` necesita `ffmpeg` y `poppler` en el servidor; el `Dockerfile` ya los incluye. Lee hasta 20 páginas o 10 minutos por llamada e indica cómo seguir.
- De Word (`.docx`) lee el texto, las tablas, las notas y los comentarios; de Excel (`.xlsx`), cada hoja como una tabla. Con `sheet` y `lines` se leen por partes. Las imágenes y los gráficos no se muestran, y los formatos antiguos `.doc` y `.xls` no se admiten.
- Telegram solo transcribe notas de voz. Para los demás audios y videos, `tg_read_file` envía el sonido a Mensajes guardados en notas de voz temporales de unos 2 minutos, las transcribe y las borra. Transcribir 10 minutos tarda cerca de un minuto.
- `tg_transcribe` puede requerir Telegram Premium: sin él, Telegram permite pocas transcripciones gratuitas o ninguna.
- `tg_feed` requiere Telegram Premium. No incluye la sección «Para ti» de Telegram: recomienda canales que no sigues y que, por tanto, no están en tu lista blanca.

## Qué puedes hacer

Una vez conectado, puedes pedirle a tu asistente cosas como estas:

**Ponerte al día**
- «Revisa mis mensajes sin leer de Telegram y hazme un resumen»
- «¿Qué escribió @alice en las últimas 24 horas?»
- «Transcribe la nota de voz que me mandó @bob»
- «Muéstrame lo último de los canales que sigo»

**Responder y comunicarte**
- «Redacta una respuesta al último mensaje de @bob, pero no la envíes todavía»
- «Envíale a @alice "listo, nos vemos a las 3"»
- «Programa este recordatorio en el chat del equipo para mañana a las 9»
- «Manda estas tres fotos como álbum al chat de diseño»

**Organizar tus chats**
- «Marca como leído el canal de noticias»
- «Fija el mensaje con la agenda en el grupo del proyecto»
- «Descarga las fotos de hoy del chat de diseño»

**Investigar y analizar**
- «Busca en todos mis chats quién mencionó el despliegue»
- «Resume la discusión de ayer en el tema "Lanzamientos"»
- «¿Quiénes son los administradores de este grupo?»

---

## Comparación con chaindead/telegram-mcp

Comparado con la versión 0.2.1 (mayo de 2026).

| | mcp-telegram | chaindead/telegram-mcp |
|---|---|---|
| Control de acceso | Lista blanca que deniega por defecto, con permisos por chat | Acceso a todos los chats |
| Enviar mensajes | Envía, edita, programa y borra, según los permisos | Solo guarda borradores |
| Archivos | Envía archivos y álbumes, y descarga los del historial | Solo texto |
| Referencias a chats | `@username`, `user:ID`, `chat:ID`, `channel:ID` | `@username`, `cht[ID]`, `chn[ID:access_hash]` |
| Búsqueda y filtro por fechas | Sí | No |
| Límite de solicitudes | Integrado | No |
| Configuración | Archivo YAML con variables de entorno | Opciones de línea de comandos y variables de entorno |

---

## Inicio rápido

### Requisitos

- Go 1.26.1 o posterior
- Una cuenta de Telegram
- Credenciales de la API de [my.telegram.org](https://my.telegram.org) (`api_id` y `api_hash`)

### Instalación

```bash
git clone https://github.com/victalejo/mcp-telegram.git
cd mcp-telegram
go build ./cmd/mcp-telegram
```

Esto crea `mcp-telegram` (o `mcp-telegram.exe` en Windows) en el directorio actual.

> Homebrew (`Prgebish/tap/mcp-telegram`), npx (`@prgebish/mcp-telegram`), `go install` y los binarios de [Prgebish/mcp-telegram](https://github.com/Prgebish/mcp-telegram/releases) instalan el proyecto original, sin las herramientas que agrega este fork.

### Configuración inicial

Crea un archivo `config.yaml`, por ejemplo a partir de [`config.example.yaml`](config.example.yaml):

```yaml
telegram:
  app_id: ${TG_APP_ID}
  api_hash: ${TG_API_HASH}
  session_path: ~/.config/mcp-telegram/session.json

acl:
  chats:
    - match: "@username"
      permissions: [read, draft, mark_read]
    - match: "user:123456789"
      permissions: [read, send, edit, react]
    - match: "channel:2225853048"
      permissions: [read, mark_read]

limits:
  max_messages_per_request: 50
  max_dialogs_per_request: 100
  rate:
    requests_per_second: 2.0
    burst: 3

logging:
  level: info
```

Las variables de entorno con la sintaxis `${...}` se reemplazan al cargar el archivo.

### Autenticación

Ejecuta el comando `auth` una sola vez para crear el archivo de sesión. Te pedirá tu número de teléfono, el código de acceso y, si la tienes activada, la contraseña de la verificación en dos pasos.

**macOS / Linux:**

```bash
export TG_APP_ID=12345
export TG_API_HASH="tu_api_hash"

./mcp-telegram auth --config config.yaml
```

**Windows (PowerShell):**

```powershell
$env:TG_APP_ID = "12345"
$env:TG_API_HASH = "tu_api_hash"

.\mcp-telegram.exe auth --config config.yaml
```

**Windows (cmd):**

```cmd
set TG_APP_ID=12345
set TG_API_HASH=tu_api_hash

mcp-telegram.exe auth --config config.yaml
```

### Configuración del cliente

El servidor se comunica por stdio: tu cliente MCP inicia y administra el proceso.

**Claude Code** (desde la terminal):

```bash
claude mcp add telegram -- /ruta/a/mcp-telegram serve --config /ruta/a/config.yaml
```

**Claude Desktop / Claude Code** (`claude_desktop_config.json` o `~/.claude.json`):

```json
{
  "mcpServers": {
    "telegram": {
      "command": "/ruta/a/mcp-telegram",
      "args": ["serve", "--config", "/ruta/a/config.yaml"],
      "env": {
        "TG_APP_ID": "12345",
        "TG_API_HASH": "tu_api_hash"
      }
    }
  }
}
```

**Cursor** (Settings > MCP Servers > Add):

```json
{
  "telegram": {
    "command": "/ruta/a/mcp-telegram",
    "args": ["serve", "--config", "/ruta/a/config.yaml"],
    "env": {
      "TG_APP_ID": "12345",
      "TG_API_HASH": "tu_api_hash"
    }
  }
}
```

---

## Servidor remoto

Con `--http`, el servidor atiende MCP por HTTP en `/mcp` en lugar de usar stdio:

```bash
MCP_API_KEY=... mcp-telegram serve --config config.yaml --http :8080
```

- Cada solicitud debe incluir la clave de `MCP_API_KEY` (32 caracteres como mínimo) en la cabecera `X-Api-Key`. `/healthz` no la requiere.
- El servidor no implementa OAuth. Para usarlo como conector de Claude, ponlo detrás de un proxy con HTTPS que gestione el inicio de sesión, agregue la clave y reenvíe las cabeceras `Mcp-*`. No lo expongas directamente a internet.
- Si la sesión de Telegram termina, el proceso finaliza con error para que Docker o systemd lo reinicien.
- Usa una sesión distinta en cada equipo y un solo proceso por sesión: Telegram invalida las sesiones que se usan desde dos conexiones a la vez.
- `tg_send` solo puede leer archivos del servidor, no los del equipo desde el que usas Claude.

El `Dockerfile` empaqueta un binario ya compilado. Monta la configuración en `/config/config.yaml` y guarda la sesión en un volumen en `/data`.

---

## Referencia de configuración

### Control de acceso (ACL)

El acceso está **denegado por defecto**. Solo se puede acceder a los chats que aparecen en `acl.chats`, y solo con los permisos que indiques.

Formas de identificar un chat:

| Patrón | Ejemplo | Descripción |
|--------|---------|-------------|
| `@username` | `@johndoe` | Nombre de usuario de Telegram, sin distinguir mayúsculas |
| `+phone` | `+79001234567` | Número de teléfono |
| `user:ID` | `user:123456789` | ID numérico de un usuario |
| `chat:ID` | `chat:987654321` | ID numérico de un grupo básico |
| `channel:ID` | `channel:2225853048` | ID numérico de un canal o supergrupo |
| `*` | `"*"` | Todos los chats de la cuenta. En YAML debe ir entre comillas |

Permisos:

| Permiso | Permite |
|---------|---------|
| `read` | Leer, buscar, transcribir, resumir y traducir mensajes; ver miembros, temas y mensajes programados |
| `send` | Enviar y programar mensajes y archivos; recibir reenvíos |
| `draft` | Guardar borradores |
| `mark_read` | Marcar el chat como leído |
| `edit` | Editar tus mensajes |
| `delete` | Borrar mensajes y cancelar los programados |
| `react` | Poner y quitar reacciones |
| `pin` | Fijar y desfijar mensajes |
| `vote` | Votar en encuestas |

Si un mismo chat coincide con varias reglas (por ejemplo, por `@username` y por `user:ID`), sus permisos se suman.

### Límite de solicitudes

La sección `limits.rate` configura un límite global para todas las llamadas a Telegram, salvo la transferencia de archivos:

- `requests_per_second`: ritmo sostenido (por defecto, 2.0)
- `burst`: tamaño máximo de una ráfaga (por defecto, 3)

### Archivos

```yaml
media:
  download: [photo, document, video, voice, audio]
  directory: ~/telegram-media
  allowed_upload_dirs:
    - ~/Documents
    - ~/Downloads
```

Con esta sección, `tg_history` y `tg_message` descargan los archivos en `directory`. En `tg_history`, el parámetro `download_to` permite elegir otra ruta, siempre que sea `media.directory` o uno de sus subdirectorios.

`allowed_upload_dirs` limita los directorios desde los que `tg_send` puede leer archivos. Sin esta opción, el envío de archivos está desactivado.

---

## Seguridad

- **Acceso denegado por defecto**: ningún chat es accesible si no está en la lista blanca. Las búsquedas globales, el feed y las comunidades omiten los demás chats.
- **Permisos separados**: editar, borrar, reaccionar, fijar y votar requieren cada uno su propio permiso.
- **Comprobación de los mensajes**: en chats privados y grupos básicos, Telegram identifica los mensajes solo por su ID, sin tener en cuenta el chat. Antes de reenviar, editar, borrar, reaccionar, fijar, votar, transcribir, resumir o traducir, el servidor comprueba que el mensaje pertenezca al chat autorizado.
- **Acceso limitado a archivos**: `tg_send` solo lee de `allowed_upload_dirs`, y `download_to` solo admite `media.directory` y sus subdirectorios.
- **Permisos del archivo de sesión**: siempre `0600` (solo el propietario puede leerlo y escribirlo).
- **Sin secretos en los registros**: los hashes de la API, los tokens de sesión y las claves de autenticación nunca se escriben en los logs.
- **Sin access hashes en las respuestas**: las herramientas nunca muestran los identificadores internos de acceso de Telegram.
- **Archivos ajenos**: `ffmpeg` y `poppler` se ejecutan sin las variables de entorno del servidor, y `ffmpeg` solo acepta formatos que no pueden hacer referencia a otros archivos. Los archivos de Word y Excel tienen un límite de tamaño al descomprimirse, y sus macros y vínculos se ignoran.
- **Límite de solicitudes**: evita el abuso accidental de la API.
- **Zona horaria local**: las fechas se interpretan en la zona horaria del sistema, no en UTC.

---

## Licencia

[MIT](LICENSE)
