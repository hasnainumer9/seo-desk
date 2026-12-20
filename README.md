# SEO Desk

A private SEO workspace for Windows. It audits a website, then helps you plan, write and track the work in one window. Everything is saved on your own computer, and there is no account to create.

Made by MetaTag Studio. Current version: **0.3.1** ([what changed](CHANGELOG.md))

![Topical map of an example plumbing site](docs/screenshots/map.png)

## What it does

| Area | Tabs | What you do there |
| --- | --- | --- |
| Overview | Sites, Budget | Keep clients or projects in separate workspaces, and track what each site costs. |
| Research | Strategy, Work log, Search Console, Bing, SERPs, Keywords, Keyword groups, Topical map, Competitors, Briefs, Audit | Find problems, choose keywords, and decide which page each keyword belongs to. |
| Content | Tasks, Write | Move pages from planned to published, and write beside the brief and keywords. |
| Off-page | Plan, All links, Forum threads, Search queries, Profiles, Competitor backlinks, Guest posts & edits, Podcast backlinks, Cloud stack, Google stacks, Foundational | Plan outreach and record every link. |

You can also add your own tabs and columns. Most tabs can be searched, sorted, imported from CSV and exported to CSV, and most edits can be undone.

### Site audit

![Audit with a health score and a list of issues](docs/screenshots/audit.png)

The audit crawls up to 1,000 pages and runs 79 checks. They cover response codes, URLs, titles, descriptions, headings, content, images, canonicals, indexing, hreflang, structured data, social tags, links, sitemaps, security, speed and mobile.

Each issue says why it matters, how to fix it and which pages have it. One click turns it into a task.

### Task board

![Task board with six stages](docs/screenshots/tasks.png)

### Keywords

![Keyword table with volume, difficulty and position](docs/screenshots/keywords.png)

## How it works

1. The app starts a small server that only your own computer can reach, and opens it in an Edge app window.
2. An audit reads the site's `robots.txt` and sitemap, then follows its links from the home page. It opens up to five pages at once and slows down when the server is busy.
3. The checks run on the pages it read, and the results become a health score from 0 to 100. An error costs the most, a warning costs less, and all notices together can take at most 10 points. A problem on many pages costs more than the same problem on one page.
4. Your tabs save by themselves. Every change is a small operation, such as "add this row", which is what makes undo possible and lets two windows stay in step.

## Get started

1. Build the app (see below) and open the `.exe` file. Windows may warn you because the file is not signed.
2. Add a website, or choose **Open the example site instead** to see every tab filled in.
3. Open **Audit** and press **Run audit**.
4. Open **Topical map** and press **Use pages from the last audit**.
5. Open **Keywords** and import a CSV from Ahrefs, Semrush, Keyword Planner or Search Console. Columns are matched by name.

### Updating

Open the new version. It closes an older copy that is still running and keeps your saved sites. If the older copy is in the middle of an audit, it is left alone and its window opens instead. Let the audit finish, then open the new version again. The version number is shown under the app name.

Closing the window does not stop the app. To stop it, open the menu at the bottom left and choose **Quit SEO Desk**.

## Working with Claude

The Claude button prepares a prompt with your site's data. You copy it into a Claude chat, then import the CSV it returns. The app does not contact Claude by itself.

## Your data

- Sites, audits and tabs are saved in `%APPDATA%\MetaTag SEO Desk`. To back up, copy that folder.
- The app has no tracking and sends nothing to MetaTag Studio.
- An audit contacts the site you enter and, if you leave those options on, the images and outside pages it links to. Speed tests send the page address to Google PageSpeed.
- An optional PageSpeed key is saved as plain text in that folder. There are no password columns, so please do not type passwords into other cells.
- The crawler follows `robots.txt` and skips links that could change something, such as add to cart, log out and delete.

## Known limits

- It is built for Windows. Version 0.3.1 was tested in a browser on Linux and has not been confirmed on Windows yet.
- Search Console and Bing data come from CSV exports. There is no live connection.
- The crawler reads the HTML a server sends. It does not run JavaScript, so a site built entirely in the browser will look empty.
- Weekly audits only run while the app is open.
- Some firewalls block crawlers. The app tells you when that happens.

## Next

- A direct connection, so Claude can read and fill the tabs itself
- Live Search Console and Bing data

## Build it yourself

You need [Go](https://go.dev/dl/) 1.23 or newer, and [Node.js](https://nodejs.org/) for the icon and version details.

```sh
cd tools
npm install
node build.mjs
```

This creates `SEO-Desk-0.3.1.exe` in the main folder. To build without Node:

```sh
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o SEO-Desk.exe .
```

Run the tests with `go test ./...`. They start local test sites with planted problems and check that each one is found, and that a clean site raises no false alarms.

### Where things are

| File | What it holds |
| --- | --- |
| `main.go` | Local server, app window and CSV export |
| `crawler.go`, `robots.go`, `page.go` | Crawling, `robots.txt` rules, and reading a page |
| `audit.go` | The checks, their explanations and the health score |
| `store.go`, `docs.go` | Saved sites, tabs, workspaces, settings, weekly audits and speed tests |
| `web/schema.js` | Every tab and column |
| `web/core.js`, `web/tables.js`, `web/views.js` | Saving and undo, the editable tables, and the special screens |
| `web/audit.js`, `web/claude.js`, `web/start.js` | Audit screen, Claude prompts, settings and the example site |
| `tools/` | Windows build with icon |

Settings for testing: `SEODESK_DATA` (data folder), `SEODESK_NO_OPEN=1` (do not open a window), `SEODESK_ALLOW_PRIVATE=1` (allow auditing local addresses) and `SEODESK_USE_PROXY=1` (use the system proxy).

## Credits

- HTML parser from the Go project, [BSD licence](internal/html/LICENSE)
- Icons from Lucide, [ISC licence](web/icons-license.txt)

SEO Desk is not connected to or endorsed by Google, Microsoft, Anthropic, Ahrefs or Semrush.
