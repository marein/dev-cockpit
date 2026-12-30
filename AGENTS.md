# AGENTS.md

Read this file before changing anything. After every change, rebuild,
restart and test. Update this file when a convention changes. It holds
general rules only. A decision about a single function that the code
cannot show stays at that function, within the comment rule below.

## Hard Rules

- **No breaking changes** to behavior, URLs, cookies, config keys, form
  fields, state files or start commands. If one is unavoidable, ask the
  user first, then build a forward migration that keeps the old path
  working. Mark such compatibility code with `TODO(v2.0.0)` and grep for
  it when preparing 2.0.0.
- **Migrations only for released states.** Compatibility code exists only
  for a shape that a released build wrote or handed out. Unreleased shapes
  change freely.
- **Moved addresses redirect.** A URL a released build handed out keeps
  answering after a surface moves, with a 308 to the new place, marked
  `TODO(v2.0.0)`. Entry points that resolve to a changing target (an area
  entry like `/editor`) answer 303 with `Cache-Control: no-store`.
- **CLI flags are never removed.** Use `flags.MarkDeprecated` or
  `MarkHidden`, ignore the value and keep parsing valid, so crontabs and
  start scripts still work. The internal `dev-cockpit assistant ...` group
  is exempt, its names, flags and output may change with any release. Its
  commands are named object first and verb last (`job-list`).
- **The update surface never expires.** The fields of the `/update/check`
  response only ever grow. The release conventions stay fixed: the feed
  shape, the asset `dev-cockpit_<version>_<os>_<arch>.tar.gz` holding a
  file named `dev-cockpit`, and `dev-cockpit_<version>_checksums.txt` with
  `<sha256>  <asset>` lines. The `TODO(v2.0.0)` marker never applies here.
- **The browser extension's version handshake never breaks.**
  `GET /api/browser-extension/version`, called with the token in
  `Authorization: Bearer`, answers the extension version the cockpit
  offers (`extension`, dotted numbers) and the API versions it speaks
  (`api`). The extension compares them with its own version and the API
  version it speaks. Path, call, field names and meaning stay forever and
  only grow, so every extension, however old, shows the right notice
  against every cockpit, and every cockpit against every extension.
  `TestTheBrowserExtensionHandshakeKeepsItsShape` pins it. The
  `TODO(v2.0.0)` marker never applies here.
- **Backup archives are a compat surface.** `internal/backup` maps
  `data/<section>/<source>` onto host paths. Never rename or reuse a
  section id or source name, only add new ones. A feature that adds
  persistent state asks the user whether and where it belongs in the
  backup. Never leave state out silently.
- **All JSON state goes through `internal/statefile`.** It reads through
  on every call, writes atomically via a tmp file plus rename, and
  quarantines a corrupt file as `<path>.broken`. Never hand roll load and
  save. Ids come from `statefile.NewID`, an entry that leaves and has to
  come back under the id it had takes `statefile.DerivedID`. Anything that
  deletes based on a read must treat an empty read as "unknown", never as
  "nothing there". A read, modify and write that must not drop other
  entries reads with `statefile.Read`, which reports a file it could not
  read. The one log beside it is the plugins' outbox
  (`internal/pluginhost/outbox.go`): append only segments of JSON lines
  that its retention removes whole, never read and written back.
- **One writer per state directory.** All state lives under one
  `--state-dir`, which belongs to one serve process. Other processes,
  including the assistant, never write state files, they call the server
  over the local API. A helper of the cockpit's own binary that a coder
  runs (claude's status line) may keep derived readings, never state, in
  a folder of its own below the coder's (`claude/status-line`).
- **User visible behavior is documented.** A changed route, control, key,
  setting or workflow updates `/docs` (`render/docs.go`) in one change.
- **UI text is plain.** Text a person reads (page intros, labels, hints,
  flashes, dialogs, `/docs`, notifications) is short, technically precise
  and plain simple English, one fact per sentence. It says what a thing
  does and never reads like AI written text: no filler, no hedging, no
  flourish, no long chains of clauses restating what the reader already
  sees. An intro is at most two short sentences, a hint a few words.
- **No source file grows beyond 800 lines.** Split it by responsibility
  before new code goes in. Some files are already above, they do not grow
  further and get split when touched. The song file
  `internal/web/static/js/dc/songs.js` holds the song data with its
  composition helpers and is exempt.
- **No comments by default.** A comment is only allowed when it is
  important and explains why, never what the code does.
- **No dead code.** After a change, check what it left unused (functions,
  types, constants, CSS, templates, routes, tests of removed behavior)
  and delete it in the same change.

## Security

- The cockpit is single user, the session is the whole authorization of
  its pages. Every POST carries a CSRF token. `@dc/http` sends the
  `X-CSRF-Token` header from `<meta name="csrf-token">`, server forms carry
  a hidden `csrf_token`.
- The server validates every input itself on save: length, count, shape
  and every id against what it names. It never forbids a character a
  value can legitimately hold and stores the value as it came, never
  escaped. Every output escapes it for its own format (HTML, Markdown,
  plain text for the CLI, CSV, PDF, whatever comes), each format has its
  own control characters and no input filter catches them all. Checks in
  the browser (`maxlength`, `required`, a script) are only a convenience,
  a hand built request meets the same rules. A refusal is a clean 4xx or
  the normal refusal flow (the form again, or a redirect with a flash)
  with a bounded message, never a 500. A message quoting what a request
  sent cuts it, a flash rides the session cookie and has to fit it.
- The local unix socket (`internal/localapi`) is the credential for local
  processes. It lives in a directory only the owner can enter, there are
  no tokens. `--as <id>` names the calling assistant or global trigger, it
  identifies but does not authorize. `callingTrigger` checks a trigger's id
  against the global triggers, a handler both may call asks `actingCaller`.
  What a trigger may not do stands in one table (`triggerRefusals`) in front
  of every handler, each with a sentence that names the way that works. A new
  command goes there or into `trigger_instructions.md.tmpl`. Routes that
  change security or host settings (approvals, compose actions, backup
  restore, sharing, trust, browser extension tokens, the Slack and Telegram bots)
  refuse the local socket. So do the editor of a workspace and the Files
  tab. An assistant and a global trigger work on their files with their own
  tools.
- A shared link (`internal/share`) is the one way into the cockpit's pages
  without a session. Its routes (`/share/<token>/...`) stand outside the
  browser group, mirror the owner's routes from one table that refuses every
  path no link may ever reach (`neverForGuest`, of `/assistants` and
  `/mention` only `guestAssistantReads` and, under `share.Write`,
  `guestAssistantWrites` and `guestComposerReads` are open, and
  `guestAssistantOwn` for the link's own answer to the question for the trust), and bind each
  request to one resource of the link: a project with its terminals and what
  the link grants there, or an assistant with its conversation, the files of
  its workspace, its jobs, its triggers, its pins and the running coders of
  its jobs. No address of a link opens the files the cockpit writes into a
  workspace (`assistant.GeneratedFiles`), the owner's memory is in them. A
  guest's POST carries a CSRF token derived from the link's token. A write
  stands under the permission that grants it (`guestRoutes.write`), read
  from the link on every request once its body is in, refuses the local
  socket and changes only what was made under the same link, except the
  files of an assistant's workspace, its model picks and its compaction. The
  token is stored as its hash, compared in constant time and never logged,
  the access log cuts it out. A link that opens nothing, and a project or an
  assistant that is not on it, answer the plain 404.
- An assistant on a link is read only unless the link grants `share.Write`.
  A guest then sends messages with quotes and files, answers open questions,
  takes back their own waiting messages and stops only an answer to their own
  messages or a compaction started through their own link. In the menu of the
  ring beside their message box they pick the assistant's models and compact
  its conversation. A model name they type never enters the coder's list,
  which all assistants share. The ring reaches a page, the picks a page and a
  stream (`guestFrames`), both under `share.Write` alone, read from the link
  each time.
  Their @ lists only the link's projects, their / the assistant's skills. A
  coder runs a skill only at the start of its prompt. The server puts a
  guest's skill there (`From.Skill`) only when the coder lists it, any other
  slash stays text.
  A quote of a file (`MessageQuote.File`), the owner's or a guest's, names only
  a path the Files tab opens for its sender, checked in one place
  (`quotableFile`). The path of a missing file passes only if the tab showed
  the file to that sender, a message quotes it or, for the owner alone, the
  draft does. Every other path gets the same refusal, which tells nothing about
  the disk.
  In the Files tab guests edit, rename and delete every file it lists, whoever
  wrote it, through three routes of the workspace's editor. Every link reaches two
  more, the trust and the address of its HTML pages, and no other. A
  guest's save never replaces a file they did not load and makes none, a new
  file comes with a message. Their rename is refused when the new path is
  hidden or a coder reads it as settings or instructions
  (`coder.WorkdirReader`). The assistant acts on this host for them, that is
  what the permission grants, approvals stay the owner's. The conversation's
  POST and the upload have handlers of their own for a guest, the owner's
  conversation POST also deletes and renames. The server marks each message
  with `assistant.FromLink`, the link's name and the link's id. The id,
  never the name, says which messages are a guest's own
  (`internal/assistant/link.go`), and it reaches no page. An unsent file
  waits in the instance's `link-upload/<link id>`, outside the workspace,
  where no address, no Files tab and no turn reaches it. It moves into the
  workspace with its message, which names only files of its own link
  (`internal/assistant/linkuploads.go`).
- The user trusts a project, an assistant or a global trigger as a whole, once,
  never a single file. That one yes counts for every feature that asks for it.
  `internal/trust` (`trust.json`, by `editorRoot.Key`) knows only who trusts
  whom. `@dc/trust` asks and follows, the asking feature words what the yes
  allows. The server checks the trust too, never the page alone. The owner and
  every share link answer for themselves, a yes of one never counts for another.
  A link answers for what it opens, whatever it grants. The local socket never
  answers (`handleTrustSave`). `Settings › Trust`
  (`internal/web/trustsettings.go`) lists the answers for the owner alone and is
  the one place that takes one back. `@dc/trust` tells every asking feature when
  a yes comes and when it ends. At its end the feature stops at once. A delete in
  the cockpit drops the answers of the owner and of every link. Answers for a
  project removed outside the cockpit and for what a link no longer opens go at
  the next start (`sweepTrust`). A project made again before that keeps its
  trust.
- The preview of an HTML file runs its scripts, so nothing of it runs or loads
  before that trust. Its page has an origin of its own
  (`internal/web/htmlpreview.go`, `@dc/html-preview`): the frame and every
  answer under `/html-preview/` carry a sandbox without `allow-same-origin`
  and without top navigation, forms are not sent, and only the cockpit may
  frame it. No cookie reaches that origin, so these routes stand outside the
  session. The page's address answers an empty page, `@dc/html-preview` sends
  it the text. The files beside it open with a key in the address. Only a
  session, a guest of the project or the assistant and, for a project, the local
  socket get one. The key of an assistant's guest opens only what the Files tab
  opens. The page's scripts can read the key. So it opens only what a page is
  made of (CSS, scripts, pictures, fonts, video, audio) below that one root and
  never a hidden file. It ends after an hour, with the trust, with the guest's
  link and with a restart, and the access log cuts it out. The page never learns
  the address of the editor, because a guest's holds the link's token. What the
  page sends is hostile input: beside its loading state `@dc/html-preview` takes
  only a bounded scroll position, a relative link after a press and the shortcut
  that hides it.
- A PDF is hostile input too. `@dc/pdf-lib` alone loads pdf.js. It gives pdf.js
  no scripting manager, so no script of a document runs, and keeps forms and XFA
  off. The version is fixed and never goes below 6.2.108, older versions run
  code of a hostile document (CVE-2026-16633). A web link of a document opens
  without opener and referrer.
- `/api/` holds the routes a token opens, never a session. No session
  route lives under it, and a token opens nothing outside it.
- A browser extension token (`internal/browserextension`) is the one way
  in beside the session, the local socket and a shared link. A send token
  opens the routes under `/api/browser-extension/` (version, targets, new
  assistant, picture, send), a control token only those under
  `/api/browser-extension/control`, until it expires, at most
  `browserextension.MaxControlDays` after it was made. These routes stand
  outside the browser group and take nothing else: no session cookie, no
  CSRF token, no token of the other kind; a session route answers a token
  as if none was sent. The token rides the `Authorization: Bearer` header
  alone, never a URL; the access log writes no header, gin's recovery dump
  masks this one, no web origin gets a CORS answer. It is random, shown
  once, stored as its hash through `internal/statefile`, compared in
  constant time, read on every request so a revoke acts on the next, and
  kept out of the backup. Only the owner's session makes, lists and
  revokes tokens. A message it sends carries the token's name, set by the
  server, so a send from a lost browser shows.
- The extension (`internal/browserextension/addon`) keeps the token in its
  own IndexedDB and sends it from its pages alone, to the configured
  origin alone, without redirects or cookies. Its manifest declares no
  content script, no web accessible file and no `externally_connectable`.
  It asks at setup for the cockpit's origin and, if the user lets it,
  every page, else it reaches a tab through `activeTab` alone. With every
  page the console catch (`internal/browser/console.js`) runs in each
  page's own world from its first script on; it holds nothing of the
  extension and the page can forge what it reports, so that lands in the
  tab's console list, never in the tray. The picker and the drawing enter
  a tab only while the user picks or draws there or points at a chip of
  its tray, run in the extension's world in closed shadow roots, take only
  trusted input, listen to the extension alone and never hold the token.
  Outside Control, only the user's click in the panel takes a picture or
  reads a page's address, title and viewport for a note without a pick.
  The tray, the console and Send stand in the browser's own panel (Safari:
  the button's popup), page text as text. The control connection
  (`control.js`) stands only while the user has Control on, with the
  button marked, and drops on Off and on a refused or expired token. Its
  commands act only in the tabs opened for them, in the `dev-cockpit` tab
  group (Safari: a mark on the button), which a tab their pages open
  leaves at once. Their clicks, keys and typing are events of the
  extension's world in the page (`control-page.js`), a picture brings the
  tab to the front for a moment.
- An assistant reaches the user's browser only through the control
  connection (`internal/web` `assistantextensiontab.go`), without an
  approval: Control on in the extension is the user's permission, Off and
  the token's revoke or expiry take it back. Each command waits in its call
  for the browser's answer, bounded, and commands to one browser run one at
  a time in the order they came. Right before a click, typing, a key or a
  scroll acts, the page's script asks the extension, which asks the cockpit
  whether the command still waits, so one a page held behind a dialog or a
  load does nothing once its call ended. A tab carries the assistant it was
  opened for and answers that one alone, a list of tabs holds its own. A
  read or a console reaches the asking assistant as its answer, marked as
  page content, a picture its workspace. Typed text is never logged or
  answered, a password field's value never read. The tabs run in the
  user's browser profile, logged in as the user. So the extension never
  acts in a tab that shows the cockpit, under any of its addresses, and no
  assistant clicks its own approvals with the owner's session. Before
  every command in a tab it asks the tab's server: every cockpit answers
  its version handshake without a token with the realm `dev-cockpit`,
  which covers unmarked addresses, fragments and JSON answers, and a
  server that does not answer is left alone. A certificate the user
  accepted in the tab holds for the tab's requests alone, the tab asks
  then. Beside that it refuses the setup's origin, every page with the
  `dc-cockpit` meta and every origin with the mark `app.js` leaves in its
  storage, and the call that acts checks again that the origin stayed.
- Actions an assistant may only take with the user's approval go through
  `internal/approval`. A chat bot (`internal/chatbot`, the Slack bot of
  `internal/slack`, the Telegram bot of `internal/telegram`) settles one the
  same way the dialog does. Only clicks of the bot's owner and the users the
  owner invited count, both set from the browser (picked there, or bound by
  a link it shows) and checked in one place (`Owner.May` of
  `internal/chatbot`). A message of anybody else or of a bot starts nothing
  until one of them approves it, and the turn reads it as material, never
  as the user's words. An approved run resolves its target again by name,
  nothing captured at the time of the request is trusted.
- Never run a user string through a shell. Split arguments, pass argv,
  put `--` before paths, keep option shaped input out of option position.
- Every short lived external process runs with a timeout and an output
  cap (`exec.CommandContext`). Long running ones (tmux control mode,
  `detach`, coder servers, external plugins) belong to the package that
  starts them.
  Background git never prompts.
- Paths from a request resolve under their root via `internal/filesystem`
  (`ResolveUnder`), including symlinks. Nothing reads outside an
  allowlisted root.
- An assistant's workspace holds files guests sent or edited and files the
  assistant wrote for them, served from the cockpit's origin. One place serves
  them (`serveWorkspaceFile`). It sandboxes every file for a guest and in the
  Files tab, and for the owner elsewhere every type it does not know to run no
  script. Beside it only the workspace's editor answers a file by address,
  pictures, clips and sounds alone, any other type as a download.
- Secrets (webhook URLs, keys, passphrases, forge tokens, Slack and
  Telegram tokens) are stored 0600 outside the shared settings store, or
  never stored and never logged. The Telegram token stands in the address
  of every Bot API call, so one function of `internal/telegram` makes every
  call and words every error without the address or the token.
- The cockpit never parses, decrypts or holds a private key. OpenSSH's
  `ssh-agent` holds them, one per kind of caller (UI, shells, coders,
  assistants with the global triggers), started by `internal/sshagent`, and
  `ssh-add` loads them. A passphrase passes through the cockpit to `ssh-add`
  over the askpass bridge, stays a `[]byte`, is cleared after use and never
  stored, and the process is not dumpable while the agents run. Each kind has
  one socket at a fixed path in the state directory, a relay to its agent,
  under its own policy. Every process of the user may open every socket, so a
  policy guards against an accident, not against intent, and the process on
  the other end is shown in the question, never decided by. A git action of
  the UI gets the UI's socket for a browser alone, `dev-cockpit git` the one
  its caller's `SSH_AUTH_SOCK` names, every other git call none. Nothing sets
  `SSH_AUTH_SOCK` for the whole process.
- A directory that holds a socket is made with `filesystem.PrivateDir`,
  which takes no link, no directory of another user and none that ever
  stood open to others, the feature then stays off.
- HTTP to a user supplied URL (webhooks, Web Push, the Ollama host, the forge
  hosts) never follows redirects and refuses link local targets
  (`internal/netguard`). The exception is a plugin's release fetch
  (`pluginhost.fetchClient`): forges serve release files behind a redirect,
  so it follows at most five, https only, with netguard on every hop. Every
  forge request goes through the one client in
  `internal/forge`, which also carries the token in a header alone and backs
  off from a server's rate limit.
- Containers the cockpit runs are built locally from embedded build
  files and never pulled prebuilt. They run as the cockpit's own uid and
  carry a label with the owning instance. Sweeps only touch resources
  that carry this instance's label.

### Security Approach

This sets how the rules above are applied, so a change does not end in one
finding per output.

- **Threat model.** Untrusted: a share link guest, a web page in the browser
  that runs the extension or calls the cockpit from another origin, a token
  that leaked or was revoked, and everything that comes from outside as
  content: answers of forges and other APIs, repository content (branch
  names, commit messages, file contents, notes), webhook and push targets.
  Trusted: the owner's session, local processes of the same uid, and the
  browser extension holding a standing token, for what the token opens.
  A page an assistant read is content like a forge's answer.
  Coders and assistants act only through the cockpit's commands, and the
  actions listed in `internal/approval` only with the owner's approval.
- **Identifiers are gated where they enter.** A value the cockpit uses as a
  name or key (branch, ref, project, host, id) has one validator per kind,
  applied at every entry, and a value that fails it is refused there with a
  clear sentence. Control and invisible characters are never legitimate in an
  identifier. "Never forbid a character a value can legitimately hold" is
  about free text.
- **Free text is escaped at the choke point of its format.** HTML through the
  templates, Markdown through one escaper in the message and note builders,
  plain text lines (CLI, notification titles and details, approval lines)
  through one writer. A new output uses these and never escapes on its own.
- **Bounds are central.** Every flash is cut in `putFlash`, every forge body in
  the one HTTP door, every stored list by its store. A call site never has to
  remember a bound.
- **A finding names its class.** A raw value at an output, a missing bound or
  an unchecked identifier is fixed at the choke point. A second finding of the
  same class at another place means the choke point is missing, not that the
  place needs a patch.
- **What blocks.** A security finding blocks when it names the attacker from
  the threat model, the entry they use and the harm beyond the cockpit's own
  display: a token or secret leaks, auth or CSRF is bypassed, a request goes
  where it must not (SSRF), code runs, a guest reaches what the link does not
  grant, data is lost. Display glitches from hostile content, absurd sizes and
  exotic input are hardening: they are collected and fixed together, and do not
  block a change.
- **Post, redirect, get.** A refused POST answers 4xx and renders the form
  again with what was sent and the error at its field; it never redirects.
  Only a POST that went through redirects, and its flash is a short fixed
  sentence that echoes no value, the details stand on the page it lands on.
  The flash is a success message, never an error and never data.

## Code Layout

The cockpit is a single Go binary. `cmd/dev-cockpit` is a thin main,
`distro` is the importable facade (a custom distribution calls
`distro.Main`), `plugin` is the experimental plugin surface and
`internal/pluginhost` is its host side for compiled and external plugins,
used by `cli` and `web`.
Everything else is in `internal/`.
The layers are listed top down, a layer imports only the layers below it.

1. **`internal/cli`**: The cobra commands and the wiring. `runServe`
   builds every service and store, connects callbacks between them and
   hands them to the web server. Only `distro` imports it.
2. **`internal/web`**: HTTP routes, handlers, SSE, templates and static
   assets. Only `cli` imports it. Handlers parse the request, call a
   service and render, with no business rules and no file IO of state.
   `internal/web/render` holds the view models and templates. Every
   route is registered in `router.go`. A few small stores still live in
   `web` (commit drafts, search drafts), new state goes into a service.
3. **Domain Services**: One package per subject, `assistant`, `approval`,
   `coder` (one subpackage per coder CLI: `claude`, `copilot`,
   `opencode`, `codex`, `antigravity`), `shell`, `terminal`, `share`, `project`,
   `trust` (whom the user trusts), `docker`, `git`,
   `editorintelligence`, `voice`, `backup`, `notify`, `push`, `restore`,
   `setup` (which setup items are done or hidden and which tips were read),
   `linecomment` (the editor's line comments, a forge's review notes among
   them), `browser` (the picker, console catch and drawing the extension
   runs), `browserextension` (the extension's tokens and control
   connections, and in `addon` the extension itself, zipped per browser
   with `browser`, `@dc/browser-context` and `@dc/filter`),
   `update`, `askpass`, `sshagent`, `activity`, `hostinfo`, `terminalstate`,
   `chatbot` (what every chat bot shares: threads tied to assistants, the
   owner and invited users, requests of others, an assistant's thread
   forwarded with its questions and approvals, the coder of a new
   assistant, fixed or asked with a button per coder while its first
   message waits in its thread, the platform behind `Platform`), `slack`
   (the Slack bot over Socket Mode on `chatbot`: tokens, the workspace's
   members, Block Kit and mrkdwn, mentions, files both ways, links of
   threads, the manifest), `telegram` (the Telegram bot over long polled
   `getUpdates` on `chatbot`: its token, the update offset, the owner's
   binding link, one topic per assistant in the direct message, a topic
   opened for an assistant from its menu, Telegram's HTML, inline keyboards,
   files both ways, voice messages transcribed by the voice service),
   `cost` (one ledger for every coder CLI, one source per CLI under it,
   `claude`, and the list prices by provider and model in `cost/price`) and
   `forge` (the forge a project's origin lives on, one subpackage per
   provider: `github`, `gitlab`).
4. **Infrastructure**: `statefile`, `settings`, `recent`, `eventbus`,
   `localapi`, `detach`, `tmux`, `proctree`, `clirun`, `filesystem`, `netguard`,
   `gitfacts`, `markdown`, `plaintext`, `keys` and `config`. It imports no service.

### Boundaries

- A service owns its state files and its locks. Nobody else reads them.
- A service knows no HTTP and no templates. It returns data and typed
  errors, the web layer words them.
- Services do not import each other sideways without need. Cross service
  reactions are wired in `runServe` as callbacks or interfaces.
- A generic package never names a caller's subject. `detach`, `approval`,
  `eventbus` and `statefile` know nothing about assistants or docker.
- Coder specifics live in the coder's own package, behind interfaces in
  `internal/coder`. Optional capabilities are separate interfaces,
  checked by type assertion. Do not add a `coder == "claude"` check
  outside it.
- Chat platform specifics live in the platform's own package behind
  `chatbot.Platform`: the core keeps the ties, members, requests and what a
  thread is owed, the platform connects, reads and formats. Do not add a
  platform check to `internal/chatbot`.
  `newChatBots` skips bots listed in `distro.Build.DisabledChatPlatforms`.
  Their settings tabs stay visible and show an alert.
- Every question has one place that answers it. Before writing a helper,
  search for the existing one (paths, names, search matching, model
  names, time parsing). Two implementations of one rule drift apart.
- `internal/git` is the only package that runs the git binary, and all
  calls go through its single helper. `gitfacts` reads `.git` files and
  starts no process. The same applies to tmux (`internal/tmux`). There a
  command tmux reports to every control client (a session made, killed or
  renamed, a paste buffer) runs through `announced`, apart from any
  control client's attach, see `controlGate`: tmux 3.4 crashes otherwise.
- `internal/docker` holds the one daemon connection and an event driven
  cache that every docker surface reads. `editorintelligence` and
  `voice` build and run their own containers through the docker CLI.
- A plugin declares, the cockpit applies. What a plugin contributes to the
  state directory or the settings goes through an Add on its `plugin.Serve`,
  or for an external plugin through its manifest, and is written by
  `internal/pluginhost` at the moment the target is ready, never by the
  plugin into a path it would have to know. Only its own `PluginStateDir`
  belongs to the plugin, it writes there itself.
- Every plugin surface, now and in the future, serves compiled and external
  plugins alike: what `plugin.Serve` adds or answers, an external plugin's
  manifest or callback socket adds or answers too, the README's table maps
  them. A new surface is done only when both kinds have it, with tests for
  both. The plugin set is dynamic, every surface asks `pluginhost.Set` when
  it renders or routes and keeps no list of its own.
- An optional compiled plugin comes and goes like an external one: every
  switch on configures it with a fresh `Serve`, every switch off ends that
  `Serve`'s context, nothing of it runs or is written while off. Surfaces
  treat every live `Serve` (`Serve.Live`) alike, on and off behave the same
  for both kinds.
- Work that must outlive the server runs through `internal/detach`.
- Texts written for a model are `text/template` files in
  `internal/assistant/templates`, fed with typed data.

## Frontend

There is no build step and no bundler. Pages are server rendered Go
templates plus ES modules.

- **Page Shell**: Every app page stands in one grid (`.dc-app` in
  `layout.gohtml`). It consists of the rail of areas, an optional list
  column (`ctx_start`/`ctx_body`/`ctx_end`), the work surface
  (`work_start`, `work_body` or `work_body_fill`) and the status line
  (`app_start`, `app_end`). Below `lg`, the rail becomes a bottom tab bar
  and the list column becomes a sheet loaded from `/ctx/<area>`. From `lg`
  up the column folds away per area and device through the first button of
  the work head beside it (`list_fold.gohtml`, `dc-list-fold`, `@dc/ctx`),
  which a page that writes its own `.dc-work-head` puts first too. From
  `xl` up an assistant's aside folds away the same way through the mirrored
  button at the end of its head (`dc-aside-fold`), per device for every
  assistant, below `xl` the eye in its place opens it as a sheet. The work
  body scrolls, the page never does. A bar that has to stay in view, like
  Save, is a `.dc-work-foot` under the body, never sticky inside it, so it
  covers no row and no focused field.
- **Guest Mode**: A page carries `.Access` (`render.Access`), the owner's
  zero value or a guest's of a link, bound to the project
  (`.Access.Project`) or the assistant the request belongs to, with what the
  link grants there. A write control shows under `.Access.Can
  "<permission>"`, a surface of the owner alone under `not .Access.Guest`,
  and every path a page links or calls stands under `.Access.Base`, in
  scripts through `appPath` (`@dc/http`). A guest never reaches the session,
  the owner's state or news, and its `@dc/store` keys stand apart from the
  owner's. A guest's assistant is the owner's bubbles
  (`chat_message.gohtml`), stream (`@dc/chat-stream`) and bounded window of
  messages (`@dc/chat-earlier`, its batches rendered by `guestChatViews`)
  under `dc-share-chat` between the owner's list column
  (`assistant_ctx.gohtml`) and aside (`assistant_aside.gohtml`). Under
  `share.Write` it has a message box of its own (`share_composer.gohtml`,
  `@dc/share-composer`) with the owner's popups for @ and / and the owner's
  context ring with its menu (`dc-assistant-picks`, `@dc/assistant-ring`).
  Unsent words, quotes and picked answers stay in the guest's browser, a file
  is uploaded at once and the browser keeps its name and thumbnail.
  `dc-assistant` never runs for a guest. A guest's status line is the
  owner's (`shell_status.gohtml`) without the spend, the setup, the songs
  and the update check. What shows the owner that something works shows the
  guest the same.
- **Templates**: They live in `internal/web/render/templates/*.gohtml`,
  view models in `internal/web/render`. One template serves every
  place a thing is shown (page, dialog, fragment, sheet). Do not render
  the same markup twice in JS. The examples of every empty area are
  `render.Example` rows, and one that asks for its coder does so through
  `coder_pick.gohtml`. Every example of the terminals and the assistants
  goes through `exampleProject` for the Party page.
- **Navigation**: `static/js/pe.js` boosts links and forms and swaps
  `[data-page-content]` without full reloads. It is copied from
  php-gaming-website, change it only with the user's permission, keep
  edits minimal and in its style. `components/app.js` is the glue. It
  holds the loading bar, the lazy element loader, `data-confirm`, a
  build check that reloads after a deploy and the global `dc:navigated`
  event. On every page it brings the active tab of each row of work
  tabs (`.dc-work-tabs`) into view. After a form it scrolls to the message
  at the top of the work body. The head is never swapped, so head values
  go stale in an open tab. `data-no-pe` opts out. On back it fires a
  cancelable `pe:popstate` before it loads the page again, the picture
  viewer cancels it for its own history entry. A link marked
  `data-file-link` opens through `openFileLink` (`@dc/termlinks`) on
  every surface, `data-no-pe` included. In the settings column
  (`settings_nav.gohtml`) Setup stands first, the other rows are sorted by
  name, the coders as one group under Coder.
- **Forms**: The POST path equals the GET path that renders the form
  (pairs in `router.go`). Create forms open in `dc-form-modal` from the
  same GET with `modal=1` and stay reachable as pages. A dialog view that
  changes while it stands, or leads to the next view, carries
  `data-form-fixed`: the dialog keeps one height and its body scrolls.
  A view that follows something the dialog already made carries
  `data-form-leave` with the page that shows it: however the dialog
  closes there, it leads to that page. A refused dialog post answers
  JSON and the dialog keeps what was typed. A `field` beside the `error` puts
  it at that field's `data-field-error`. One that changed what its view
  shows answers the view again as HTML under its 4xx.
- **Custom Elements**: One per file in `static/js/components/`. Shared
  code lives in `static/js/dc/` and is imported as `@dc/<name>` (toast,
  dialog, contextmenu, http, dom, events, ctx, store, filter, rowdrag,
  swipe, theme, etc.). A component imports `@dc/*`, from other
  components only the exported helpers of `dc-form-modal` and the
  `dc-time` element. A time on a page is a `dc-time`, a relative one
  moves on by itself.
  Behavior lives in elements and modules. There are no free page scripts
  and no window globals besides `window.pe` and `window.app`, config
  travels in attributes. Four inline scripts run before the modules load:
  the head's theme, the first paint landing of a conversation in
  `chat_end.gohtml`, the one in `assistant_watching.gohtml` that shows an
  assistant's aside at once where the device kept no place of it, and the
  one in `app_start.gohtml` that folds the list column and the aside where
  the device folded them. They hide nothing else.
- **Shared Modules**: There is one `escapeHtml` (`@dc/dom`), one tooltip
  (`@dc/tooltip`, installed once by `app.js`, it speaks for every `title` and
  every icon only control's `aria-label`; a control held for its own purpose
  carries `data-own-hold`, a refresh that compares live markup reads it
  through `withoutTip`), one test for
  Ctrl or Cmd plus Enter (`isModEnter`, `@dc/dom`), one context
  menu with row menus and long press (`@dc/contextmenu`), one row drag
  (`@dc/rowdrag`), one way the user sorts a `dc-assistant-list` by hand with
  the order kept on the server (its `order-url`, `@dc/list-order`,
  `takeOrder`), one list of form rows a user adds and
  removes (`dc-rows`), one field for a whole script (`script_field.gohtml`, its text
  field stays the form's while `dc-script-field` shows the editor), one edit
  in place of a list's row that says a refusal at
  its field (`@dc/row-edit`), one placement and hit marking of a popup over
  a message box, the @ list's, the / skill list's and the template picker's
  (`@dc/composer-popup`), one swipe (`@dc/swipe`), one token match with its row ranking (`@dc/filter`, `rankRows`),
  one project palette (`@dc/project-palette` over the `project_palette_*`
  templates), one follow of a conversation's end with its jump to end button
  (`@dc/chat-follow` over `chat_end.gohtml`), one pin mark and control of a
  thread's messages with the pins frame they follow, whether the thread
  shows one and the landing on one (`@dc/chat-pins` over `chat_pin` in
  `chat_message.gohtml`), one pin bar
  over a thread with its list (`dc-pin-bar` over `assistant_pins.gohtml`),
  one quote selection toolbar, composer quote tray and jump with passage
  highlight (`@dc/quote-selection` turns a selection into a quote,
  `@dc/chat-quote` uses it for a thread and `@dc/file-quotes` for a file, where
  a bar at the foot counts the quotes while a sheet covers the message box,
  `@dc/chat-quote-tray` draws the tray and `@dc/chat-quote-spot` jumps, both
  over `chat_quote.gohtml`, `@dc/quote-press` makes the whole card the target of
  a click, a file's card opens the file through `@dc/chat-files` and
  `@dc/file-passage` finds the passage; a highlight is made of elements over the
  text, never of `CSS.highlights`, which Safari does not reliably repaint),
  one painter of the button at the end of a message box, whatever it stands for,
  and of the Quote button in a file (`@dc/send-face`),
  one control after a file's link in a message that opens it in the Files tab
  (`markdown.FileOpen`, `@dc/chat-files`), without text, so nothing of it
  reaches a quote or a copy,
  one copy button of a fenced code block in a thread (`codeCopy` in
  `internal/markdown`, `@dc/chat-code`), without text too,
  one bounded window of a long
  conversation's messages, its batches coming in and leaving as its reader scrolls (`@dc/chat-earlier`
  over `assistant_earlier.gohtml` and `assistant_later.gohtml`), one inline diff of two texts the way the editor draws it (`@dc/inline-diff`), one line the user drags between two sides, of a side by side diff or of code and its preview (`shareDivider` of `@dc/editor-divider`), one keeper of the row at the top of the editor's code, which stays there when the text wraps anew and is saved by line and column, because a `scrollTop` does not bring it back (`rowKeeper` of `@dc/editor-scroll`), one list of changed files with its filter, tree and batches (`changeList` of `@dc/editor-changes`, a caller's own file rows beside the editor's in `@dc/editor-change-rows`, in an aside through `@dc/aside-file-list` over `assistant_filter_box.gohtml`), one gutter mark of the lines that carry line comment threads (`@dc/comment-gutter`), one element under a line of a code view, a thread's card or a field (`@dc/line-blocks`), one card of a line comment thread (`line_thread.gohtml`), one reading of a workspace's files that answers link (`assistant.Files`, `chatMedia`), one growth of a text box with its text (`growTextarea` with `keepGrown`, `@dc/dom`), one focus the page moves by itself, hidden after a mouse or a finger (`moveFocus`, `@dc/dom`), one brief mark where something just landed (`flash`, `@dc/dom`), one character count of a pasted text and the file it becomes (`@dc/paste-file`), one way files get into a message box with their tray (`Attachments` of `@dc/assistant-attach` over the `attach_*` templates), one way from a picture to a canvas and back to a file, its thumbnail included (`@dc/picture`), one editor of a picture, asked through `dc:edit-picture` (`dc-image-editor` over `image_editor.gohtml`), one viewer of the pictures and clips of a thread over PhotoSwipe (`dc-lightbox`, the thread's scroller, a clip opened by the View control after it, `markdown.ClipViewControl`), one page of an HTML file (`@dc/html-preview`), one view of a PDF (`dc-pdf-view`, the only user of `@dc/pdf-lib`), one view of the editor's files that are no text (`@dc/editor-viewer`), one question or note in place of a pane's content, in the look of a stopped coder's tab (`@dc/pane-ask`), one CodeMirror view of a single text outside the editor (`@dc/code-view`), one language per file name (`@dc/editor-language`), one guarded save of a text with its two questions (`@dc/file-save`), one tag filter over a project list (`@dc/tags`), one autocomplete over a repository's branches, remotes, tags and commits (`@dc/ref-picker`, in the editor's sheet or in `ref_sheet.gohtml`), one reading of a message template's placeholders (`@dc/placeholders`), one first pull of a secondary region (`@dc/deferred`), one hold of the row a reader looks at over a refresh (`@dc/held-line`), one terminal
  theme table (`@dc/terminal`), one popup door
  (`@dc/dialog`, SweetAlert for dialogs only) and toasts via `@dc/toast`
  (Bootstrap toasts). New surfaces reuse these, never copy them. A question
  before an action is `confirm` of `@dc/dialog` in the look of `@dc/prompt-view`,
  a form asks it through `data-confirm`; one before a delete or another
  destructive action names its kind (`kind`, `data-confirm-kind`), and what
  goes along with it stands as its `warning` (`data-confirm-warning`). A
  question for a name or a value is `promptText` in the same look, a message
  with one button `notice` with its kind (`info`, `success`, `error`) and a
  wait `loading`. A dialog
  with fields or rows of its own builds on `formView` or `promptView` of
  `@dc/prompt-view` and passes them as details (`field`, `note`, `item`),
  never as markup of its own. Markup a server rendered, like release notes,
  is the `html` of a `long` detail, its links open only over http(s) and in
  a new tab. A tag is
  shown through `tags.gohtml`, wears its color as `dc-tag-<color>` and is
  pointed at by its id everywhere (filters, links, `data-tag`, form fields).
  The tag disc after a name stands in a `.dc-tagged` box, so the name
  always wins.
- **Lifecycle**: Set up in `connectedCallback` behind a re-init guard,
  tear down everything in `disconnectedCallback`. Use one `AbortController`
  per element for all listeners, close streams, disconnect observers,
  clear timers, dispose xterm and CodeMirror. Nothing outlives the element.
  `terminal-attach` and `dc-assistant` tear down only once they are still
  off the page a microtask later, so a DOM move (an editor tab changing its
  group, a split of the groups) keeps their stream.
- **Assets**: Reference static files through the manifest,
  `{{ asset "/css/style.css" }}`, never by raw path
  (`internal/web/static_assets.go`). The import map in `layout.gohtml`
  maps every `@dc/*` module, every component tag, the CodeMirror
  packages and PhotoSwipe to hashed URLs. The element loader imports an undefined tag
  by its name, so add the tag there when adding a component. Never
  import by raw path. Third party code (Tabler 1.5.1, Bootstrap JS,
  SweetAlert, CodeMirror, xterm, PhotoSwipe, pdf.js) comes from jsDelivr, nothing
  is vendored.
- **Styling**: Tabler and Bootstrap utilities first, custom CSS only where
  they cannot do it. Colors go through `--tblr-*` variables, work in both
  themes and never use hardcoded palette values. `[hidden]` always wins
  over a `d-*` utility. `@dc/theme` owns the scheme, listen to `dc:theme`
  and ask `isDark()`, never read `prefers-color-scheme` directly.
- **Browser Extension**: Its pages (`internal/browserextension/addon`) are
  not cockpit pages: no CDN, no `@dc/*` module but `browser-context.js`
  and `filter.js`, which the zip carries, and a small CSS of their own
  that follows the browser's color scheme.
- **Live Updates**: There is one SSE stream, `/events` (`internal/eventbus`,
  client `@dc/events`, `onServerEvent`). Events are small signals that
  name what moved (`terminals`, `projects`, `docker`, `git`, etc.), never
  content. Each client pulls its own fragment or JSON and swaps it. It
  coalesces bursts behind one request in flight and keeps scroll, focus
  and unfolded state. Beside a long list the swapped element keeps its
  place (`takeOver`, `@dc/dom`): Chromium styles every node under an
  element again once a child is inserted or removed anywhere but at its
  end. On every connect, the server sends a snapshot of
  all signals so a reconnect catches up. An element loads after its
  markup, so the stream can bring its signal before it listens: once it
  stands it asks `missedServerEvent(type)` and pulls once. A ping arrives
  every 15s, the client reconnects after 45s of silence. A pull that
  answers after the page moved on is dropped. A pull whose route builds a
  `render.Page` carries `PULL` (`@dc/http`), so the flash of an action waits
  for the page that action leads to.
- **Priority and Secondary Regions**: A page answers with its priority
  content alone, what the page is for (the conversation, the file, the
  form), and never waits for the rest. A region is secondary when the
  page's task goes on without it and it costs more than the priority
  content (git, a forge). The page renders it as a placeholder carrying
  `deferred` and the address of its fragment, with what it can show
  cheaply (cards without git). The fragment route renders the full region
  and is the one the region refreshes from on its signals. Its element
  hands its pull to `deferred` of `@dc/deferred` when it connects, which
  pulls every region of a page side by side once the page stands, covers
  the signals it missed and takes `deferred` off after the first pull. A
  placeholder takes the room of what it stands for, so its pull moves
  nothing on the screen. Nothing waits for that pull.
- **Pointer and Touch**: Decide by input capability (`pointer: fine`,
  `any-pointer`), not by width. Autofocus only on a fine pointer. Keyboard
  opened menus mark their first row, pointer opened menus mark nothing.

## Domain Model

- **Coders and Shells**: They are tmux sessions (`internal/tmux`). One
  instance serves every installed coder CLI. A coder's settings pages live
  under `/settings/coders/<coder>/...`. Terminal pages attach via
  `terminal-attach`/`terminal-input` islands, several per page in a split.
  Session metadata (tab order, groups, columns) lives in tmux user options.
  A coder's id names the session it runs and changes with it. Its launch
  (`coder.Running.Launch`) names its terminal from start to end. A view that
  stays open through such a change, like an editor tab or the coder's page,
  holds the launch.
- **Setup**: `/setup` is the start page of the settings. It lists optional
  features that are off until the user sets them up, and tips below them.
  The list keeps its order, a done or hidden item folds at its place.
  One list (`setupEntries`, `internal/web/setup.go`) feeds the page, the ring,
  the dots, the line on an item's settings and the notification. A new item
  needs an entry there, its picture in `setup.gohtml` and a `Check` with its
  id where it starts to work. An item only links to its settings
  page, the fragment of its URL is the id of the place that page marks. An
  item with several pages, like the tabs of Messengers, has that id on each.
  The server alone decides what the line on an item's settings says
  (`setupWayOf`), `dc-setup-way` pulls and shows it. Once nothing is open it is
  gone.
  `internal/setup` keeps the state in the settings store and answers from
  memory, so a page asks no service. Done is for good. `Check` runs at the
  start and on the events of an item's own service and reads only what that
  service holds. `Meet` compares the list with the items met before and rings
  once for the open ones an update added. From then on it rings each time the
  last open item gets done, not when it is hidden.
  The tips are a list of their own (`setupTips`,
  `internal/web/setuptips.go`). Who changes a control a tip names changes the
  tip too, `setup-tips-use.js` follows each but the install tip. A tip this
  instance cannot use is not offered. Opening a tip marks it as read for good.
  No tip counts in the ring or lights a dot.
  Guests and local calls never see or change the setup.
- **Editor**: One large component (`editor.js`) over the routes in the
  editor group (`/projects/:name/editor/...`). It reads git and writes it
  only through a short list of explicit actions (commit, push, pull,
  fetch, checkout, branch, tag, clone, revert). There is no staging,
  stash or merge UI. A save carries the version it was loaded from and
  never overwrites a file that changed on disk. Diffs are computed in the
  browser. Per screen settings live in localStorage, per install settings
  in the settings store (`editor-*` keys). Its root is a project or a
  workspace. The workspace of an assistant opens under
  `/assistants/:id/editor`, that of a global trigger under
  `/triggers/:id/editor`. Only `editorRoot` (`internal/web/editorroot.go`)
  and `@dc/editor-root` decide which. Code asks for a workspace
  (`isWorkspace`, `home.workspace`). It asks for the kind of owner only where
  the two differ. All roots share the file routes (`registerEditorFiles`).
  Everything else of a project is off in a workspace. What is kept per editor
  goes by the root's key. A browser forgets what it keeps of a deleted root
  once it pulls the list of its kind (`keepEditors`, for projects
  `heldProjects`), a new kind of key goes into `KEYS` of `@dc/editor-root`. A
  list that may miss a living root forgets nothing, an empty one included.
  `editorRoot.event` builds every signal that all
  roots send. A write route calls `editorRoot.mayWrite` with every entry it
  changes or makes, which refuses the files the cockpit writes
  (`assistant.GeneratedFiles`). The
  Files tab (`handlers_assistant_files.go`, `@dc/assistant-files`,
  `dc-file-view`) reads the workspace through one set of handlers for the
  owner and a guest, and writes only through the editor's routes. It shows HTML
  files and PDFs with the editor's modules. Its trust is that of the assistant's
  editor (`rootOf`).
- **Assistants**: `internal/assistant` holds several independent
  conversations, each with its own directory under
  `assistant/instances/<id>/` and a shared memory. A turn runs the coder
  CLI in the assistant's workspace and acts only through the cockpit's
  own commands over the local API (the `./cockpit` wrapper). A message may
  carry what others wrote before it (`Others`, a Slack thread before a
  mention), which its prompt frames as material, never as the user's words
  (`others.md.tmpl`). It may carry where and by whom it was written off the
  page (`From`, `from.md.tmpl`) and whether it is the transcript of a voice
  message, which its head on the page shows (`chat_from`). The prompt also
  says that the answer is posted there as it stands. The source is an
  id (`slack`, `telegram`, `link` for a guest of a shared link), one table
  names its label and mark (`SourceOf`). A tool call its coder would ask
  about is an approval the turn waits for (`tool-approval-serve`, for a
  coder that asks through a hook `tool-approval-ask`,
  `approval.Service.Await`), with no note in the thread. What the cockpit
  writes into a thread unasked starts folded or unfolded as its kind's
  switch under Settings › Assistants › Thread says, rendered so by the
  server for every surface that shows the thread. Jobs, triggers and
  approvals belong to one assistant. The message templates
  (`assistant/templates/`) are shared like the memory but the user's
  alone: nothing of them reaches an instruction file.
- **Trigger Pause**: `paused` is a state beside standing, done and expired
  (`triggerpause.go`). `Standing` means an event fires the trigger, `Open`
  means it is standing or paused. `matches` and `hold` refuse every event for
  a paused trigger. A restart can bring a job's end after the resume, `slept`
  refuses one from before it (`ResumedAt`). Guests see a paused trigger as
  standing.
- **Global Triggers**: They belong to no assistant (`GlobalOwner`,
  `globaltrigger.go`), stand in no list or count of the assistants and no
  guest reaches them. One engine fires both kinds. What one does and runs on
  stands on it alone: a coder and a model always, `ModelCLI` for the CLI's own
  default, stored when it is made (`pickGlobal`) and moved by no default or
  ring. The memory never reaches it. A reaction runs under the trigger's id in
  `assistant/triggers/<id>/workspace`. `Reactor.Add` makes it before it stores
  the trigger. The files are in `trigger-files` there, those of an assistant in
  `assistant-files`. Code asks `assistant.Files` for the folder. `--file` puts
  copies there (`TriggerSpec.Files`), only a local call may name their paths.
  Its answers and the notes of its approvals and compose runs (`keepNote`) land
  in the history beside it and ring as `trigger:<id>`. Its spend counts in an
  area of its own beside the projects and the assistants (`cost.AreaTriggers`),
  what it starts counts on its own. Its instruction file lists its commands, `--help` says the
  rest, text an assistant's file needs too stands in `shared.md.tmpl`. A coder it starts is the user's, with no job and no
  owner, only what needs an assistant's thread is refused. They are an area of their own, `/triggers`
  (`globaltriggers.go`), where the CLI's `--global` posts and lists too. The
  rail has it under Assistants, on a phone the Cockpit sheet opens its list
  (`triggers_ctx.gohtml`, `/ctx/triggers`). Text a person reads calls them
  global triggers, only the rail's label is short. The user sorts their
  list by hand. The order is the order of the entries in their file. A new one
  goes to the top, only a sort moves the others. `trigger-list` ignores that
  order and sorts by `SortTriggers`. The examples of the empty area
  (`triggerexamples.go`, their tasks `trigger_example_*.md.tmpl`) run in
  any cockpit as they stand. `dc-trigger-history` pulls what
  came after its newest entry (`?after=`) and touches no entry in between.
  Workspace files are served sandboxed. An open approval carries the trigger's
  page (`gitPromptView.Page`), which shows it as a card (`dc-approval`)
  instead of the dialog.
- **Trigger Conditions**: A condition (`condition.go`) stands between a fire
  and the reaction, the same for an assistant's trigger and a global one. A
  trigger has at most one. A new kind adds a field to `Condition`, a case to
  `askCondition` and its place on the form (`web/triggercondition.go`): an
  entry of `conditionKinds` and a `data-trigger-condition-box` with its
  fields, which post while hidden. Only `decide` turns an answer into met, not
  met or failed. Not met leaves no trace but `ConditionRun`. The input is a
  JSON object with the facts of the events in `events` (`eventfacts.go`).
  `lastRun` beside them, which the task's prompt names too, is just before
  the last turn began (`TriggerTurn.Began`) whose task came through, only
  `conclude` moves it. A new source or field of an event adds its facts there,
  and fields are only ever added. A refusal is a `ConditionError`, it names its
  part and stands at that field. The form's example of the input
  (`ConditionExample`) comes from the functions that make the real events, a
  new event gets one in `exampleEvent`. Row and page show the condition through
  `trigger_condition_line.gohtml`. A script runs through `clirun.RunScript`,
  the one runner of stored scripts. An AI (`conditionai.go`) is a turn like
  the reaction, `RunCondition` in the register: a restart takes it over,
  whatever ends the check ends it. The wording of `condition_prompt.md.tmpl`
  is measured on a cheap model, measure cases that start the task and cases
  that do not again after a change. Guests see nothing of a condition
  (`Message.ForGuest`, `guestTriggersData`).
- **Code Navigation and Voice**: `internal/editorintelligence` and
  `internal/voice` run fixed server profiles in Docker containers that
  the cockpit builds and owns, with idle timeouts and caches under the
  state directory.

## Notifications

- There is one meaning, a target (coder, shell, job, run) has news.
  `internal/notify` has no finer event kinds and classifies nothing. A
  target holds at most one unread entry, follow ups within 30s are
  swallowed unless the resolver marks them urgent or a failure follows
  news that did not fail, which it then replaces.
- Signals are coder native, never parsed from pane content: claude hooks,
  copilot's bell, an opencode plugin, codex's bell read against its
  rollout (`coder.BellReader`), OSC 133 marks for shells. Hooks and plugin
  events enter through the notify inbox under the state directory.
- The title says what happened in one fixed sentence per kind, at most
  32 runes. The detail line names the target and carries any text. All
  wording lives next to `notifyResolver` in `internal/cli`.
- Opening a target's page marks it read. The client holds new news for a
  short grace period, so a read in another tab can cancel it.
- Blue marks news, red is for errors only (`news_dot.gohtml`). News that
  reports a failure is marked by the place that knows it failed
  (`TargetInfo.Failed`), never read from its title, and its icon and toast
  wear red. Its unread dot stays blue, the dot means unread.
- `internal/push` forwards unread news off the page (Web Push, webhooks)
  after a short re-check.

## Build/Run/Test

- The cockpit runs on the host, not in a container. Host specific build,
  run and restart steps are in `AGENTS.local.md` (gitignored). If it is
  missing or wrong, ask the user and update it.
- After a change, run `gofmt`, `go vet` and `go test` for the touched
  packages, then build, restart the instance and check its health, then
  run the e2e runner of the feature. A change to a page a guest sees
  too, the editor, the terminals, the assistants, docker or the status
  line, also runs `project-share.js` and `assistant-share.js`. Restart
  before any browser test.
- e2e tests are executable Playwright runners in `tests/e2e/`, one per
  feature, run headless in Docker (`dc-e2e` image, in its own network
  namespace, so container starts on the host abort nothing in flight).
  Setup, commands, the per feature index and conventions are in
  `tests/e2e/README.md`. Do not use curl, it skips client JS, SSE, forms.
- Runners drive throwaway instances with their own state directory,
  project and tmux server. Never attach to or act on a session a runner
  did not create, scope destructive selectors to the runner's own project.
- Inside a cockpit terminal `$TMUX` is set, and tmux takes its server
  from it, not from `TMUX_TMPDIR`. A bare `tmux kill-server` there, even
  behind `TMUX_TMPDIR=`, ends the cockpit's own tmux server with every
  coder and shell. End a throwaway tmux server only through its socket,
  `env -u TMUX tmux -S <socket> kill-server`. Start a throwaway under
  `env -u TMUX -u TMUX_PANE` with a short `TMUX_TMPDIR` that exists
  before the start, a missing one falls back to the default server
  without an error. A script's stop path follows the same rules.
- Stop a process only by its PID, noted at its start or read from its
  own port, after `ps -o args= -p <pid>` shows the exact path of your
  own binary. Never kill by a pattern (`pkill -f`, `pgrep -f`,
  `ps | grep`): `dev-cockpit serve` also matches the main instance and
  the shell running the command, whose command line holds the pattern.
  The parent of a pane's process is the tmux server, never kill it.
- The main instance, its binary, its state directory and its tmux
  server are off limits to runners, probes and cleanup. It restarts
  only through the step in `AGENTS.local.md`.
- A check reads real visibility (computed style, box), never the
  `hidden` attribute alone. Check that things disappear, not only that
  they appear. Keep a runner in sync with the feature it covers.
