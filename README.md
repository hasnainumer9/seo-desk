# SEO Desk

A private SEO workspace for Windows. It audits a website, then helps you plan, write and track the work in one window. Everything is saved on your own computer, and there is no account to create.

Made by MetaTag Studio. Current version: **0.4** ([what changed](CHANGELOG.md))

![Start here shows the next step and the best search to work on](docs/screenshots/start.png)

## What it does

| Area | Tabs | What you do there |
| --- | --- | --- |
| Overview | Start here, Planner, Sites, Budget, Connections | See the next step, plan on sticky notes, keep clients in separate workspaces, and connect other services. |
| Research | Strategy, Work log, Search Console, Bing, Analytics, SERPs, Keywords, Keyword groups, Topical map, Competitors, Briefs, Audit | Find problems, choose keywords, and decide which page each keyword belongs to. |
| Content | Tasks, Write, Fixes | Move pages from planned to published, write beside the brief and keywords, and apply fixes to the live site. |
| Off-page | Plan, All links, Forum threads, Search queries, Profiles, Competitor backlinks, Guest posts & edits, Podcast backlinks, Cloud stack, Google stacks, Foundational | Plan outreach and record every link. |

You can also add your own tabs and columns. Most tabs can be searched, sorted, imported from CSV and exported to CSV, and most edits can be undone.

### Start here

The guide finds searches where your site is already close to the top, then walks you through improving one page: set it up, edit it, fix other problems, promote it, and compare the numbers after four weeks.

### One-click fixes

![Suggested edits with the old and new text side by side](docs/screenshots/fixes.png)

An AI writes the suggestions. You see the old and new text, change it if you like, and press Apply. Nothing reaches the website before that, and each fix can be undone.

| What it fixes | How |
| --- | --- |
| Missing, long, short or repeated titles and descriptions | New text, saved in Rank Math or Yoast, or shown by the helper plugin when there is no SEO plugin |
| Images with no text | The AI looks at the picture and describes it |
| Broken pages | A redirect to the closest live page |
| Links that take a detour, and dead links | The link is corrected, or removed while the words stay |
| A page that almost ranks | Edits to single paragraphs, plus new sections. Pictures, recipe cards and layout are not touched |

A fix is refused when someone edited the page in the meantime, so newer work is never overwritten.

### Planner

![Sticky notes for today, this week, later and done](docs/screenshots/planner.png)

### Topical map

![Topical map of an example plumbing site](docs/screenshots/map.png)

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
3. Follow **Start here**. It always shows one next step.
4. Open **Connections** when you want numbers from Google or one-click fixes.

### Updating

Open the new version. It closes an older copy that is still running and keeps your saved sites. If the older copy is in the middle of an audit, it is left alone and its window opens instead. Let the audit finish, then open the new version again. The version number is shown under the app name.

Closing the window does not stop the app. To stop it, open the menu at the bottom left and choose **Quit SEO Desk**.

## Working with Claude

There are three ways, and you can use any of them:

- **Claude app:** download the extension in Connections and open it in Claude Desktop. Claude can then read and fill your tabs and suggest fixes, using your Claude subscription. It cannot delete anything or change your website.
- **API key:** used for one-click fixes inside SEO Desk. Claude, OpenAI, Gemini and OpenRouter work. The service may charge for each use.
- **Copy and paste:** the Claude button prepares a prompt with your site's data.

## Connections

| Service | What it does | What you need |
| --- | --- | --- |
| WordPress | Applies the fixes you approve | The helper plugin from Connections, and an administrator who approves SEO Desk |
| Google Search Console and Analytics | Brings in searches, pages and visitors once a day, and checks whether pages are in Google's index | Your own free Google Cloud project. Access is read only |
| Bing Webmaster Tools | Brings in searches and pages | An API key |
| Google PageSpeed | Speed tests | Nothing, or a free key to raise the limit |

## Your data

- Sites, audits and tabs are saved in `%APPDATA%\MetaTag SEO Desk`. To back up, copy that folder.
- The app has no tracking and sends nothing to MetaTag Studio.
- Keys and logins are locked with Windows data protection in `keys.dat`, so only your Windows account can open them. They are never shown again.
- When you ask for AI suggestions, the text of those pages, and images that need a description, go to the AI you chose. Nothing is sent otherwise.
- The WordPress login is only sent to its own website, over https.
- An audit contacts the site you enter and, if you leave those options on, the images and outside pages it links to. Speed tests send the page address to Google PageSpeed.
- The tabs themselves are not locked, so please do not type passwords into cells.
- The crawler follows `robots.txt` and skips links that could change something, such as add to cart, log out and delete.

## Known limits

- It is built for Windows. Version 0.4 was tested in a browser on Linux, against a real WordPress site with Rank Math. Google, Bing and the AI services were tested with stand-ins, and Yoast has not been tested yet.
- One-click fixes need WordPress. Text inside page builders such as Elementor, Divi, Beaver Builder and Bricks cannot be edited, and titles in AIOSEO, SEOPress and The SEO Framework are not supported.
- The originality check compares with the pages you choose and your own site, not the whole web.
- The crawler reads the HTML a server sends. It does not run JavaScript, so a site built entirely in the browser will look empty.
- Weekly audits only run while the app is open.
- Some firewalls block crawlers. The app tells you when that happens.

## Next

- Fixes for structured data and category pages
- Support for more SEO plugins

## Build it yourself

You need [Go](https://go.dev/dl/) 1.23 or newer, and [Node.js](https://nodejs.org/) for the icon and version details.

```sh
cd tools
npm install
node build.mjs
```

This creates `SEO-Desk-0.4.0.exe` in the main folder. To build without Node:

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
| `secrets.go`, `connect.go`, `google.go`, `ai.go` | Locked keys, sign-ins, Google, Bing and the AI services |
| `fixes.go`, `blocks.go`, `wordpress.go`, `wpplugin/` | Suggestions, safe article edits, WordPress and its helper plugin |
| `article.go` | Reading a live article, and the originality check |
| `claude.go` | The direct connection for the Claude app |
| `web/schema.js` | Every tab and column |
| `web/core.js`, `web/tables.js`, `web/views.js` | Saving and undo, the editable tables, and the special screens |
| `web/guide.js`, `web/fix.js`, `web/connect.js` | Start here, planner, fixes, connections and Analytics |
| `web/audit.js`, `web/claude.js`, `web/start.js` | Audit screen, Claude prompts, settings and the example site |
| `tools/` | Windows build with icon |

Settings for testing: `SEODESK_DATA` (data folder), `SEODESK_NO_OPEN=1` (do not open a window), `SEODESK_ALLOW_PRIVATE=1` (allow auditing local addresses) and `SEODESK_USE_PROXY=1` (use the system proxy).

## Credits

- HTML parser from the Go project, [BSD licence](internal/html/LICENSE)
- Icons from Lucide, [ISC licence](web/icons-license.txt)

SEO Desk is not connected to or endorsed by Google, Microsoft, Anthropic, Ahrefs or Semrush.
