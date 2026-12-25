<p align="center"><img src="web/static/icon.svg" width="72" alt="Cropmark logo"></p>
<h1 align="center">Cropmark: Highlight AI alternative in Go</h1>
<p align="center">A self-hosted place for pictures of your screen. Take one, cover what is private, point at what matters, then ask about it, build a guide or report a problem.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![The editor with a picture of a till program, a red box, an arrow and a line of text](docs/screenshots/editor.jpg)

## What it does

- **Take a picture**: paste, drop, choose a file, or take one frame of a window through the sharing dialog of your browser. The sharing ends at once, or after a countdown you choose, and a red sign shows while it is on
- **Edit in the browser**: cut, cover, box, arrow, number and text, with mouse, touch or keyboard, and undo
- **Cover for good**: covers and cuts are painted into the picture before anything is sent. The server never gets the original
- **Ask about a part**: draw a frame, write a question and look at the exact picture, instruction and address before you press Send
- **Guides**: pictures in order with a line and a text for each. Every save is a version you can open and restore. Two people who save at once do not overwrite each other
- **Problem reports**: picture, steps, expected and actual result, status and comments
- **Search**: titles, notes, captions, reports, text you typed and text a model read
- **Links**: for a picture or a guide, with an end date and an optional password. End them at any time
- **Export**: a guide as Markdown with pictures, or as one HTML file without scripts
- **Keep and delete**: a workspace rule for unused pictures, and one page to download or delete everything of yours

## What it is not

Cropmark is a web app. It cannot see your screen by itself, takes no picture without you, does not float above other programs and has no shortcut for the whole computer. It does not recognise people. Taking a frame of a window needs a desktop browser and HTTPS (or localhost). On a phone, choose a picture from your gallery instead.

## How covering works

| Step | What happens |
| --- | --- |
| Before saving | Your browser fills the covered area with one colour in the pixels themselves, then makes a new file |
| On the server | The file is checked by content and size, decoded, and written anew without metadata. SVG is refused |
| Covering later | The stored picture and its preview are replaced and overwritten in the database. Questions about the earlier picture, the parts that were cut out for them and the text a model read are deleted |
| What stays | Text you typed yourself, copies that others downloaded, and backups of the server. Pictures that scripts send through the API arrive as they are |

## Who sees what

| | Private picture or guide | Shown to the team | With a link |
| --- | --- | --- | --- |
| You | Yes | Yes | Yes |
| Colleagues | No, also not owners and administrators | Yes | Yes |
| Anybody with the link | No | No | Until it ends, with the password if there is one |
| A connected model | Only the part you send, after you saw it | The same | The same |

Whoever runs the server can technically read the database and its backups.

## With and without a model

| | Without | With a model that accepts pictures |
| --- | --- | --- |
| Taking, editing, covering | Yes | Yes |
| Guides, reports, links, export | Yes | Yes |
| Search | Words you typed | Also text the model read, after you checked it |
| Questions about a picture | No, and the page says why | Yes |

Words inside a picture are treated as content. The model gets no tools, and its answer is shown as plain text, so a picture cannot start anything in the app. The answer itself can still be wrong or misled by such words.

## Screenshots

| A guide made from pictures | A problem report |
| --- | --- |
| ![Steps with pictures and a list of versions](docs/screenshots/guide.jpg) | ![Picture, steps, expected and actual result, comments](docs/screenshots/report.jpg) |

| Check what will be sent | Everything the team can see |
| --- | --- |
| ![The framed part of a chart, the question and the address of the model](docs/screenshots/check.jpg) | ![Pictures with covers and marks](docs/screenshots/pictures.jpg) |

| Writing a guide | Search |
| --- | --- |
| ![Form with steps and pictures](docs/screenshots/guide-edit.jpg) | ![Found words are marked](docs/screenshots/find.jpg) |

| Keep and delete | Administration |
| --- | --- |
| ![Rule for unused pictures, download and deletion](docs/screenshots/rules.jpg) | ![Platform administration](docs/screenshots/admin.jpg) |

| Public site | Mobile |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | <img src="docs/screenshots/phone-edit.jpg" width="260" alt="The editor on a phone"> |

## Send a picture from a script

```bash
curl -X POST "http://127.0.0.1:8080/api/v1/pictures?title=Nightly%20report" \
  -H "Authorization: Bearer YOUR_KEY" --data-binary @screen.png
```

Pictures from scripts are visible to the team. The API never shows private pictures or guides.


## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search across pictures, guides and reports, CSV for reports and collections, all of your own things as one zip |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, model connection, activity log, all modules |
| Editor | Create and change records, start work |
| Viewer | Read and export |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/highlight-ai-alternative-source-code.git
cd highlight-ai-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

Any OpenAI-compatible endpoint whose model accepts pictures works, such as a vision model in Ollama, vLLM or LM Studio, or a hosted one. The picture is sent as a `data:` address inside the message. A model that only takes text answers with an error, and the app says so.

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.
- Pictures can have up to 16 million points and 6 MB per upload. The editor makes larger ones smaller.
- Pictures are stored in the database file. Plan disk space and backups for that.
- Questions were tested with a stand-in for a model. How good answers are depends on the model you connect.
- Capture was tested in Chrome with a test source. Safari and Firefox were not part of the checks.

## License

[MIT](LICENSE)

## Notice

Cropmark is an independent project. It is not connected to, endorsed by or derived from Highlight AI. The name is used only to describe what kind of product this is an alternative to. Demo pictures show an invented program and an invented shop.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
