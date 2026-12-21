# Changelog

All notable changes to X-Node are documented here. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

The release workflow publishes the section of the tag as the GitHub release body, so every release has a short human-readable summary of what changed. Keep each bullet on a single line: GitHub turns every newline in a release body into a hard break, so a wrapped bullet would render as a narrow column instead of using the full width.

## [1.7.48] — 2026-12-21

### Changed

- **The Update card explains an incompatible Yggdrasil package in plain words.** Instead of the raw crash text "signal: illegal instruction (core dumped)", the card now says that the official Yggdrasil 0.5.16 package needs AVX instructions the server's CPU does not have (common on virtual servers with the qemu64 model) and that the node keeps the working Yggdrasil release; `x-node update check` prints the same sentence. The reason is stored as a kind, so an existing record from 1.7.47 is translated without probing the package again, and a package that was built for another architecture or did not start in time gets its own explanation.

## [1.7.47] — 2026-12-21

### Fixed

- **An update no longer installs a Yggdrasil package that cannot run on the server's CPU.** The official 0.5.16 amd64 build contains AVX instructions that old virtual CPUs (for example the QEMU qemu64 model) do not have: the binary dies with SIGILL, and the package postinst had already truncated yggdrasil.conf, leaving the node without Yggdrasil; the updater and install.sh now run the binary from the package in a temporary directory first and keep the working release when the probe fails, and a failed dpkg step restores the configuration read before it.
- **The Update card explains a Yggdrasil package that cannot run here** instead of offering an upgrade that would fail, and `x-node update check` prints the same reason; the start-up sync does not retry a release already probed as incompatible until the expected Yggdrasil version changes.

## [1.7.46] — 2026-12-21

### Fixed

- **Upgrading X-Node now upgrades Yggdrasil too.** The in-place upgrade replaced only `/usr/local/bin/x-node` and `x-node-peerprobe`, so a node updated from the dashboard kept the old Yggdrasil package and the Yggdrasil card still showed 0.5.15; the upgrade now installs the Debian package of the release this build expects (0.5.16), re-applies the peer timeout patch with the timeout the node already uses and restarts yggdrasil.
- **The Update card shows the Yggdrasil version next to the expected one.** When X-Node is already the latest release but Yggdrasil is older, the card offers **Upgrade Yggdrasil to 0.5.16** (`sudo x-node update ygg` does the same), and a daemon that was just replaced by an upgrade from an older release runs that step once by itself in the background.
- **`x-node update check` reports the installed and expected Yggdrasil versions**, and `x-node update ygg` upgrades only the Yggdrasil package without touching the X-Node binaries.

## [1.7.45] — 2026-12-21

### Changed

- **Yggdrasil 0.5.16 is installed by default.** The installer now downloads 0.5.16, whose routing fixes cover multiple links to one peer, broken path recovery, stale coordinates and peer add/remove races; the peer timeout patch accepts both 0.5.15 and 0.5.16 because the binary signatures are the same, and the backup is refreshed on upgrade so "revert" restores the original of the installed release.
- **Removing a peer the core does not know is not an error.** Yggdrasil 0.5.16 refuses to remove incoming or temporary links with "peer is not configured"; the supervisor and the dashboard treat that answer as the link already being gone.

## [1.7.44] — 2026-12-05

### Changed

- **The peer timeout starts at half an hour.** A minute was still shorter than the deepest Doze window of a phone, so an exit node dropped the link of a sleeping client and the client rebuilt it on every wake; the installer, the Settings page and `ygg-patch apply` now start with 1800 seconds.

## [1.7.43] — 2026-12-05

### Changed

- **The compact layout switch sits in the sidebar.** The switch was buried in the Web interface card of the Settings page, so changing the layout meant leaving the tab you were on; it now sits next to the theme buttons and saves itself, and the card keeps the stored value.

## [1.7.42] — 2026-12-05

### Fixed

- **The wake watchdog waits for the request it just started.** A tab that came back from a long sleep could be reloaded ten seconds after the wake while its first status request was still running; the watchdog now leaves an in-flight request alone and reloads only a page that stays silent with nothing pending.

## [1.7.41] — 2026-12-05

### Fixed

- **A dashboard that came back from a long sleep recovers on its own.** A tab left hidden for hours can return with stopped timers and no request in flight, which left the panel frozen until the page was reloaded by hand; a watchdog now asks for the status again whenever the page is visible but silent, and reloads it once as a last resort.

## [1.7.40] — 2026-12-05

### Fixed

- **The dashboard refreshes within a few seconds after a long sleep.** The first status request of a tab that came back from the background waited for a dead keep-alive connection for ten seconds, so the view kept the old numbers; the request now has a three-second deadline, the health pill says "updating…" and the fresh counters are painted before the peer and traffic calls finish.

## [1.7.39] — 2026-12-03

### Changed

- **The peer timeout can go up to an hour.** The limit was five minutes, which a phone misses while Doze skips its alarm slots; an exit node of a sleeping client can now be set to 1800 seconds and the dashboard, the command line and the configuration accept the same range.

## [1.7.38] — 2026-12-01

### Changed

- **The peer timeout starts at sixty seconds.** Ten seconds were not enough for a phone whose screen is off, so the installer and the Settings page now start with a minute; an installation that already has a value keeps it.

## [1.7.37] — 2026-11-30

### Fixed

- **The patch state sits in the middle of the button row.** The line next to Patch yggdrasil and Restore original was stretched by the flex row and its text hugged the top edge; it is centred now.
- **The timeout field names its unit.** Settings → Public peers reads "Peer timeout on silence, s" instead of leaving the reader to guess what the number means.

## [1.7.36] — 2026-11-30

### Added

- **The exit keeps a sleeping phone connected.** Yggdrasil closes a peer link after three seconds without a packet, and a phone whose screen is off cannot answer that fast, so the installer raises the limit to ten seconds inside the binary; the stock file stays in `/var/backups/yggdrasil.upstream` and the package is held, so an apt upgrade does not undo it.
- **`x-node ygg-patch` manages the patch on a deployed node.** `status`, `apply`, `revert` and `timeout` work without the installer, and the patch only touches the 0.5.15 builds for amd64, arm64 and arm.
- **Settings → Public peers patches and restores the binary.** A Peer timeout field and the Patch/Revert buttons sit with the peer settings, and the Yggdrasil card on the dashboard writes `original` or `patched` next to the version.
- **The installer asks about the patch.** The question comes with the other settings and defaults to yes, `--no-ygg-patch` leaves the binary alone, and `--upgrade` applies the patch as well.

### Fixed

- **The 32-bit ARM installer downloads the right package.** The Yggdrasil release names that build `armhf` while the archive calls it `arm`, so the `.deb` URL answered 404 on armv7.

### Changed

- **Removing X-Node puts the stock Yggdrasil back.** A kept package gets its original binary, the `apt-mark` hold is released and the `PeerTimeout` key leaves `yggdrasil.conf`.

## [1.7.35] — 2026-11-29

### Changed

- **The browser tab names the node.** The page title reads "X-Node - <Node name>" with the name from Settings → Node, so several open panels are told apart in the tab strip.

## [1.7.34] — 2026-11-29

### Changed

- **The country of the peer search sits before the replace switch.** Settings → Public peers ends with "Country for the peer search" and the "Replace dead or slow peers" switch follows it, so the search field stays with the other peer search settings instead of trailing the switch.

## [1.7.33] — 2026-11-28

### Fixed

- **The clients see the chain download again.** The readiness probe made the status answer "ready" as soon as the resolver replied, and a resolver answers ordinary names through its forwarders while the chain is still loading, so the progress line disappeared from both Y-Node clients. The state follows the panel again: syncing with the percentage while the chain grows, ready once the rounded percentage reaches 99.
- **The installer prints the dashboard once.** The web line is gone from the reference list and lives only in the final framed block with the password and the credentials path.

### Changed

- **Check interval and the dead-peer timeout have the width of the peer count field.** Both are ordinary columns of the settings grid now, next to "Automatic peers to keep", instead of a half-width pair.

## [1.7.32] — 2026-11-28

### Changed

- **The installer prints the password of an existing panel.** A reinstall keeps the old password and used to print only the path of the credentials file; the final web block now reads the value from that file, so the operator can sign in without opening it.
- **`x-node dns status` names the resolver state.** The line says whether the resolver already answers names, next to the service state and the chain counters.

## [1.7.31] — 2026-11-28

### Fixed

- **The exit DNS stops reporting "loading the chain" on a working resolver.** The panel percentage is rounded down, so a chain that was one block behind read 99% and the clients kept the loading line on screen forever; the status now asks the resolver itself with a test query and reports ready as soon as it answers.
- **The dashboard puts Check interval and the dead-peer timeout on one line.** The two duration fields of Settings → Public peers share a row instead of wrapping on a wide screen.

### Changed

- **The installer ends with the web panel block.** The URL, the login, the password and the path of the credentials file are printed together at the very end, framed apart from the reference list; a reinstall that keeps the old password points at the credentials file instead of printing an empty value.

## [1.7.30] — 2026-11-28

### Added

- **The peer form sets the health window.** Settings → Public peers carries Check interval and Dead peer timeout next to the list, the API accepts `checkInterval` and `deadTimeout` with the list itself, and the settings endpoint returns both, so the dashboard shows the stored values instead of the defaults.
- **The exit status names the chain download.** The exit API reports `dnsState`, `dnsSyncPercent`, `dnsSyncHave`, `dnsSyncHeight` and `dnsNodes`, so a client can show how far the Alfis resolver has got with the chain instead of calling a syncing resolver dead.

### Changed

- **The peer list is capped at twenty.** A larger value is clamped on load and refused with "1..20" by the settings form, the peers endpoint and the installer, and the dashboard says that three to five peers are enough for a healthy tree.

## [1.7.29] — 2026-11-26

### Fixed

- **The first peer search runs on a fresh install.** A complete list at startup used to postpone the catalogue search for the six-hour refresh interval, so the three seed peers were never replaced by faster ones and the log had no replacement line; the search time is now stored in the state file, a fresh install probes at startup, and the pool is ready for automatic replacement.

## [1.7.28] — 2026-11-25

### Changed

- **The landing page answers like an API and is built on the server.** The script with the moving counters is gone: a visit now returns a card with the JSON body of an unauthorised request, and the daemon fills the timestamp and the request id on every request, so a reload always shows a fresh pair while the status is a real 401 with no-store.
- **nginx proxies the landing page to the daemon and keeps a static fallback.** A node whose daemon is down still answers with the same card, with dashes instead of the timestamp, instead of a 502 page.
- **The installer renders the design only.** The palette, the fonts, the alignment and the host name are still drawn per installation, and the renderer stops the installation when a placeholder other than the two dynamic ones is left unfilled.

## [1.7.27] — 2026-11-25

### Changed

- **The stub page is a dashboard that looks alive.** The status page now shows requests per second, connections, load average, memory, latency percentiles, cache hits, traffic and uptime as cards over a throughput chart and a service table, and the numbers move every second in the browser instead of sitting still as one frozen snapshot.
- **Every installation gets its own design.** The palette (dark or light), the layout (wide or compact), the fonts, the host name, the node id, the build id, the deploy date and every counter are drawn at install time from a random seed, so two X-Node hosts never serve the same page, and the installer fails instead of shipping a page with an unfilled placeholder.

## [1.7.26] — 2026-11-25

### Changed

- **The QR code of the first invite is a third smaller.** The code is drawn with the low recovery level and a one-module quiet zone: 59x30 terminal characters instead of 69x35, which is 27% fewer cells for the same link. The link itself is printed below the code, so a camera that refuses the smaller code still has the text.
- **The confirmation prompt defaults to yes.** Enter continues the installation; only an explicit `n` aborts it, so the one-liner no longer needs a typed `y`.
- **The facts block moved below the QR code.** The invite and its code are what the installer is for, so they come first and the reference list of addresses, ports and paths follows as a separate block at the very end. The "Useful commands" list is gone: `x-node --help` covers it and the block was the longest part of the output.
- **The DNS line points at the dashboard path.** A server with the Alfis panel shows `https://<host>/<random>/dns/` instead of the bare `http://[address]:8082/`, the same URL that goes into the credentials file, so the panel is reached the way the rest of the node is.
- **The installer opens its own ports in a running firewall.** ufw and firewalld are updated with the peering port, the stub page on 80, the resolver on TCP and UDP, and the SOCKS5/API ports, so the paragraph that asked the user to open TCP by hand is gone. A firewall that is not running is left alone.
- **Every installation serves its own status page.** The default page of the stub site is rendered at install time from a template with a random host name, node id, uptime, load average, memory, workers, connections, requests, cache hit ratio, build id and deploy date, so two X-Node hosts no longer answer with the same "Service is running" page.

## [1.7.25] — 2026-11-25

### Fixed

- **Removal runs as a single command again.** With `curl … | sudo bash` the standard input is the script itself, and the uninstaller took that for a missing terminal and stopped with "stdin is not a terminal; pass --yes". The questions now come from `/dev/tty` while bash keeps reading the script from the pipe, so the one-liner stays interactive; a run with no terminal at all still needs `--yes`.
- **Click-to-copy fields in the dashboard copy the value as it is written**, with the square brackets around IPv6 addresses: the SOCKS5 `[address]:port`, the IPv6 source, the Yggdrasil address and subnet, and the DNS listen address. The brackets were added for the display only, so the clipboard got a bare address that is not a valid host in a URL or a host:port pair.

## [1.7.24] — 2026-11-22

### Changed

- **Find peers starts with the servers of this node's own country.** The probe sorted the whole catalogue by a plain TCP connect and spent its window on whatever answered first, so a country with a hundred servers could take the whole round while the local ones were never asked, and a server that geolocated abroad tested the wrong neighbourhood. The round now keeps the local country as a prior: three quarters of the window go to its servers, the rest to the closest foreign countries, so a faster neighbour across the border is still found, and the candidate list itself stays ordered by the measured Yggdrasil time.
- **The country of the search can be pinned.** A new `peerCountry` setting takes a catalogue slug such as `united-states` or an ISO code such as `US`; it is editable in **Settings → Public peers**, saved by the dashboard overlay and shown by `x-node peers status`. Empty, which is the default, asks GeoIP. The progress line above **Find peers** now names the country the round is ranked around.

## [1.7.23] — 2026-11-21

### Changed

- New default limits, tuned for a busier exit: **Clients allowed** is 32, **Connections per client** is 256 and **Connections total** is 8192. The web session lifetime defaults to `0`, so the dashboard session never expires and the password is not asked again. The values apply to a fresh install and to any field missing from `config.json`; an existing configuration keeps the numbers it already stores.

## [1.7.22] — 2026-11-21

### Fixed

- The **Dashboard** paints the last known answer at once when the user returns to it and refreshes in the background, so a stuck request can no longer leave the view on "Loading…" until the page is reloaded.

## [1.7.21] — 2026-11-21

### Fixed

- The **Dashboard** loads by itself after the browser tab was hidden for a long time. A status request started before the tab went away could be stuck on a keep-alive connection the network had already dropped, and the five-second tick was up to a minute away; the dashboard now repaints from a fresh request as soon as the tab is visible and when the user returns to it from another tab.
- The **Clients** page shows the current app version of Y-Node clients. The server already stored the version sent at registration, but the clients only registered once; the updated clients refresh their device name and version on every connect, and a new registration no longer requires a new invite.

## [1.7.20] — 2026-11-16

### Added

- Clients can change their own label through the API (`POST /v1/label` and the `label` field of registration), limited to 32 characters. **Clients → Registered clients** has a new **Allow clients to change labels** switch, on by default; with it off only the operator can rename a client.
- The **Configuration** tab shows the main configuration with the dashboard overlay merged in, so the editor contains the values the service actually runs with. Saving that file no longer resets the settings made on the **Settings** tab: the merged values are written into `config.json` and the overlay is removed only after they are part of the file.

## [1.7.19] — 2026-11-14

### Fixed

- The **Destinations** list in the client popover shows the destinations of the open connections only. A closed connection used to leave its target in the list until the last connection of that client closed, so the popover could list three destinations while the row said `TCP = 1`. The heading now reads **Open destinations**, and a target disappears as soon as its own connection ends.

## [1.7.18] — 2026-11-12

### Fixed

- `--purge` leaves a clean server. It removes the `yggdrasil` user and group the package purge keeps, the `x-node.config.*`, `alfis.conf.*` and `yggdrasil.conf.*` copies in `/var/backups`, and nginx when this installer added it and it serves nothing else; the installer records the nginx package in the manifest so a web server that was already on the machine stays.
- The one-line installer removes its unpacked release from `/tmp` when it finishes instead of leaving a `tmp.XXXXXXXXXX` directory behind on every run.

## [1.7.17] — 2026-11-11

### Fixed

- A reinstall over a kept state directory serves the web interface on the address the installer prints. The dashboard stores its settings in `/var/lib/x-node/settings.json`, which the daemon applies over `config.json`, so after `uninstall` and a new install the daemon kept the old random path while `config.json` and nginx got a new one and the printed address answered 404. The installer now takes the effective name, web path, port, bind address, TLS mode, IPv6 mode and DNS ports from the overlay first and falls back to `config.json`.

## [1.7.16] — 2026-11-11

### Fixed

- The one-line installation works: `curl -fsSL https://raw.githubusercontent.com/MrKsey/x-node/main/install.sh | sudo bash` downloads the latest release and installs it. A script that arrives on standard input stopped at `BASH_SOURCE[0]: unbound variable`; the bootstrap now keeps the terminal for the questions, drains the pipe so curl no longer reports `Failure writing output to destination`, and downloads the release for `--uninstall` too.
- The README and `--help` no longer suggest `sudo bash <(curl ...)`. sudo closes the descriptor behind the process substitution, so bash reported `/dev/fd/63: No such file or directory` and curl `(23) Failure writing output to destination`. Installer and uninstaller options follow `-s --`, for example `... | sudo bash -s -- --yes`.
- The installer copies `uninstall.sh` to `/usr/local/share/doc/x-node/`, so the removal command printed at the end keeps working after the temporary download directory is gone.

## [1.7.15] — 2026-11-11

### Added

- The **Note** of an invite becomes the label of the client it registers. When the invite allows more than one device, the label gets the client number as a suffix, so three registrations of an invite noted `Home` appear as **Home 1**, **Home 2** and **Home 3** in **Registered clients** and in `x-node clients`.

### Fixed

- **Default quota** reaches new clients again. The client editor sent every field of the quota form on save, which stored an explicit entry with the shown zeros and that entry overrode the defaults for good. The editor now writes the quota only when a limit actually changes, marks the row as **own limits** when the client has its own entry, and says whether the client uses the default limits or its own.
- The request log says **api token: sent** or **api token: none** instead of the misleading **token yes/no**. A client that registers with an invite authenticates with the invite in the body and receives its token in the answer, so **none** means the request carried no token, not that the client has none.

## [1.7.14] — 2026-11-11

### Fixed

- **Remove** in **Registered clients** deletes the client for good. The live counters keep a row after the last connection closes, so the deleted entry came back in the next poll as an **open** client with no registration date; the list now shows a runtime row only when the node runs without an allowlist. Remove also closes the connections the client has open, and `x-node clients` no longer lists such a ghost either.

## [1.7.13] — 2026-11-11

### Fixed

- An API token is issued only to a client that has none. The app registers on every connect to refresh its device name and version, and each registration replaced the token, so the value in the app changed on every reconnect and a token created with **New token** was overwritten by the next connection. Rotation still happens through **New token** and `x-node allow token`, and a client that lost its token still gets one from `/v1/token`.

## [1.7.12] — 2026-11-11

### Changed

- `x-node doctor` prints the address it tested after **listenAddress is in 200::/7**, so the line names the configured Yggdrasil address instead of looking like a bare prefix.

### Fixed

- **Registered clients** no longer writes **suspended** twice: the badge next to the address is gone and the state remains in the **State** column.

## [1.7.11] — 2026-11-11

### Fixed

- **Registered clients** gives **Client** the widest column and puts the label on the first line next to the address, then **TCP** and **UDP**, **Today** and **Month**, a wide **Quota**, **Last seen** and the action buttons in two rows of three. In a narrow column the label moves to its own line instead of widening the table.
- `x-node peers` reports the live peer count instead of the value the node was installed with, lists the pinned manual peers it used to hide, and separates automatic, manual and inbound links. On a node whose dashboard had set two automatic peers and two manual ones it printed **4** and three rows while Yggdrasil had six links.
- `x-node status`, `x-node dns status` and the dashboard build the Alfis panel link from the public URL in the settings. A `publicURL` that ended with a slash produced `/<random>/web/<random>/dns/` instead of `/<random>/dns/`, and that address answered 404.
- `x-node doctor` now checks the settings the daemon actually runs with. It read only `config.json`, so it reported a stale name, timezone and peer count, and failed **API /v1/health** with `unexpected name` whenever the name had been changed in the web interface.

## [1.7.10] — 2026-11-10

### Changed

- **Settings → DNS server** left-aligns the **Listen** field: a host and port are read from the start, and the right-aligned value sat far from its label on a wide card.
- **Registered clients** shares the free width evenly between **TCP**, **UDP**, **Today** and **Month** instead of sizing the first two to their short numbers. On a window of 1920 px and wider the four columns are now exactly equal; on a narrower one they stay as close as the space allows, because the address and the action buttons cannot shrink further.

## [1.7.9] — 2026-11-10

### Changed

- The **Peer link** row in the **Yggdrasil** card is a read-only field that copies its value on click, left-aligned and without the separate **Copy** button, like **SOCKS5** in the **X-Node** card.
- **Registered clients** gives the **Client** column about 10% more width on a wide window and takes it from **Quota**, which no longer grows to a quarter of the table while the address column stays at its content width.
- **Settings → DNS server** puts **Listen** and **Alfis web password** on one line, so **Listen** is as wide as **Source address** in **IPv6 outbound** instead of losing a third of its width to an empty grid track.

## [1.7.8] — 2026-11-10

### Changed

- The **IPv6 source** row in the **X-Node** card and the **Subnet** row in the **Yggdrasil** card are read-only fields that copy their value on click, right-aligned like **SOCKS5** and **Address**, instead of a plain text cell that wrapped a long address onto a second line.

## [1.7.7] — 2026-11-10

### Fixed

- Switching tabs in the web interface after a long idle now works on the first click. A keep-alive connection that a proxy or a NAT had already dropped left the first request of the page unanswered for minutes, so the old view stayed on screen until the tab was reloaded. Every API call now has a deadline, a `GET` is retried once on a fresh connection, and the view shows a short **Loading…** placeholder instead of the previous tab while it waits.
- A slow answer that arrives after the user has already moved to another tab no longer paints over the new one: every render carries a generation number and an outdated response is dropped.
- The status endpoint answers in bounded time: the DNS state from the root helper has an 8-second deadline instead of the 20-minute upgrade one, `systemctl is-active` and `is-enabled` are asked in parallel with a 4-second timeout each, and the GitHub release check gets 15 seconds instead of 45.

## [1.7.6] — 2026-11-10

### Fixed

- **Logs** with **Wrap lines** off keeps the width of the card and scrolls sideways inside the log box instead of stretching the page to the longest line. On a phone the old behaviour pushed the whole layout past the screen edge.

## [1.7.5] — 2026-11-10

### Fixed

- An existing node updated to 1.7.4 kept the old `alfis.conf`, where the Alfis panel still listened on the Yggdrasil address while the dashboard proxy dialled loopback. The **Open Alfis web UI** button then stayed on **Waiting for the Alfis web UI…** until the DNS switch was toggled off and on. The daemon now compares the installed `alfis.conf` with the file it generates and rewrites it once at start when they differ, so an upgrade needs no manual step.

## [1.7.4] — 2026-11-10

### Added

- The **DNS server** card shows **syncing N%** with the block counters while Alfis downloads the chain on its first start, plus a hint that the sync keeps a CPU core busy. Turning the DNS server on raises a toast with the same warning.
- **SOCKS5** and **Listen** in the **DNS server** card are read-only fields that copy their value on click and are right-aligned like the **Address** field. The **Alfis web password** in Settings is read-only, copies on click and has a **New** button that generates a fresh password.
- **Settings → DNS server** gives the **Listen** and **Alfis web password** fields the same width as the **Source address** field in the IPv6 card.

### Changed

- A newly created invite appears in **Active invites** as soon as it is created, instead of waiting for a page reload.
- **Registered clients** gives the Client column only the width its address needs: the address and the info icon stay on one line, and **Today**, **Month** and **Quota** get the free space.
- IPv6 addresses are shown in square brackets throughout the web interface, including the dashboard KPI, the IPv6 source, the subnet, SOCKS5, the DNS listener, client addresses and peer addresses.
- The **Open Alfis web UI** button waits for the first successful answer from the panel and shows **Waiting for the Alfis web UI…** with a spinner until then. The panel status is cached for 10 seconds, so a starting Alfis does not slow the dashboard poll.
- The Alfis web interface binds to loopback by default and is reached only through the dashboard at `https://<address>/<random>/dns/`. An existing `webListen` equal to the old Yggdrasil-address default is migrated, so the panel no longer fails while the tunnel interface is not up yet.
- The `yggnode://` exit link no longer carries `dns` and `dnsport`: Y-Node reads the resolver from the status API, like quotas, so the link stays valid when DNS is turned on later.

## [1.7.3] — 2026-11-09

### Changed

- The installer now defaults **API port** to `0`: the registration and status API share the SOCKS5 listener under `/v1/...`, so a fresh install opens one port instead of two. The summary, the firewall rules and the example config use the effective port.
- The **Yggdrasil** card puts the **peer link** last and drops **Public key** and **Routing entries**. The address and the peer link are read-only fields without scrollbars, like the **Listen** field in Settings → DNS server.
- The **DNS server** card no longer repeats the **Web UI** row: the **Open Alfis web UI** button below the table already opens it.
- IPv6 addresses on the dashboard are shown without square brackets, and the content width no longer changes when switching tabs.

### Fixed

- **Automatic peers to keep** now counts only automatic peers: a manual peer that is also present in the managed list no longer takes one of the requested slots, so the supervisor tops the list up to the configured number.
- The peer supervisor keeps the last working link instead of replacing it with a faster candidate, so a node with a single live peer does not drop to zero connected peers during a handshake.

## [1.7.2] — 2026-11-09

### Changed

- The **Yggdrasil** card keeps its width: the address and the peer link are read-only fields that scroll sideways inside the card instead of stretching the page.
- The **Alfis web UI** is proxied through the dashboard: when the interface lives at `/<random>/web`, the panel is at `/<random>/dns/` on the same TLS endpoint, and the dashboard and Settings links open it there. The installer adds the nginx location; the proxy keeps the Alfis password.
- **Registered clients** puts the client label and the suspended pill on the second line next to the device details, so the address and the info icon stay alone on the first line.
- **Configuration → Configuration files** lists `config.json`, `yggdrasil.conf` and `alfis.conf` with their full paths, validates `alfis.conf` with the Alfis parser and has a **Restart DNS (Alfis)** button.

## [1.7.1] — 2026-11-09

### Changed

- The **Yggdrasil address** card keeps the address on one line: it scrolls sideways instead of breaking in the middle of the IPv6 address. The separate address strip is gone.
- The **peer link** is back inside the **Yggdrasil** card: it sits in the facts table on one line with a **Copy** button, next to the other node parameters.
- The **DNS server** card is directly below the **Yggdrasil** card instead of beside it, so the resolver reads as part of the node it belongs to.
- **Help** is a sidebar item under **Logs** and opens the guide in a new tab. The guide exists in English and Russian: the first visit follows the browser language, a switcher in the header remembers the choice, and `?lang=en` / `?lang=ru` selects it explicitly.

### Fixed

- Turning the **DNS server** on after installation now downloads Alfis automatically instead of failing with "Alfis is not installed". The binary comes from the X-Node release archive with a verified checksum; an upstream Alfis release is the fallback for a local build.

## [1.7.0] — 2026-11-09

### Added

- **DNS server for clients.** X-Node can install and run [Alfis](https://github.com/Revertron/Alfis) as `x-node-dns.service` on the Yggdrasil address of the exit, so clients get a resolver that answers `.ygg` names and forwards ordinary names to upstream resolvers. The installer asks about it (on by default), writes `/etc/x-node/alfis.conf`, installs the binary and starts the unit. `x-node dns status|on|off` manages it from the shell, and `Settings → DNS server` has the switch, the Alfis web password and a link that opens the Alfis panel in a new tab.
- The dashboard has a **DNS server** card beside the X-Node and Yggdrasil cards; the three cards share one row and one height on a desktop. The card shows the unit state, the listen address, the password and the link.
- The status API and the exit link advertise the resolver: `capabilities.dns`, `capabilities.dnsAddress`, `capabilities.dnsPort`, and the `dns` / `dnsport` parameters of the `yggnode://` link, so Y-Node can offer it as **DNS from exit node**.
- The **Help** button under **Recent log lines** opens a static guide about X-Node and Y-Node in a new tab: roles, tabs, settings, the DNS flow and troubleshooting, with two diagrams.
- **Wrap lines** switch in **Recent log lines**, on by default; turning it off keeps long stack traces on one line and scrolls sideways.
- Installer options `--dns`, `--no-dns`, `--dns-port`, `--dns-web-port` and `--alfis-version`; the manifest records the DNS settings and the uninstaller removes the unit, the Alfis binary and, with `--purge`, the DNS state.
- Release archives bundle an Alfis build with the `webui` feature, so the **Open Alfis web UI** link works. The upstream `nogui` binaries are built without that feature; when such a binary is installed instead, X-Node keeps serving DNS, does not pass `--web-ui` to it and hides the link. The Alfis source is published next to the binaries under the AGPL.

### Changed

- The dashboard address strip puts the **Yggdrasil address** and the **peer link** on one line with horizontal scrolling, so both are readable in full. The peer box is gone.
- The six client actions are arranged in two rows of three on a desktop, which keeps the action column narrow; the tablet card layout still fills the row.
- `x-node status` has a **DNS server** section.

## [1.6.22] — 2026-11-08

### Fixed

- **Session lifetime** accepts `0` and `unlimited`: the web session then never expires and the password is not asked again. The cookie is persistent, so it survives a browser restart, and the new value applies to the open sessions without a service restart.

## [1.6.21] — 2026-11-08

### Added

- The **Clients** tab has a **QR / link** button for every client: it shows the QR code and the `yggnode://` link that add this exit to a client that is already allowed, without creating an invite. `x-node allow link <address>` does the same in the CLI, with `-json` for scripts, so an exit profile deleted in Y-Node can be restored.
- The status API reports `capabilities.ipv6State` and a real `capabilities.ipv6` value, so Y-Node stops sending IPv6 traffic to an exit that cannot reach it.

### Fixed

- Outbound IPv6 is checked with a real connection instead of only an assigned address: a host whose interface is up but whose provider does not route IPv6 is reported as **broken** instead of available, and such destinations are no longer dialled.
- The dashboard, the IPv6 settings card, `x-node status` and `x-node doctor` tell "no address" apart from "address assigned but not routed" instead of showing "IPv4 only" for a misconfigured host.

## [1.6.20] — 2026-11-07

### Fixed

- Stopping or restarting yggdrasil no longer stops x-node: `x-node.service` carried `Requires=yggdrasil.service` and `PartOf=yggdrasil.service`, and nothing started x-node again when yggdrasil came back, so the exit stayed down until it was started by hand.
- The daemon waits for the Yggdrasil address instead of exiting when it is missing, so a boot or a yggdrasil restart no longer leaves the web interface down and the exit keeps running while the address is gone.
- The root helper repairs an installed `x-node.service` when it starts: `Requires=yggdrasil.service` becomes `Wants=yggdrasil.service`, `PartOf=yggdrasil.service` is dropped, and every other line is kept, so an installation updated from the dashboard gets the fix on the next `x-node-helper` start.

## [1.6.19] — 2026-11-07

### Changed

- On the **UDP relay** card the two switches share one row, so the **Resolve domain names (ATYP=domain)** toggle lines up with **Registration API** on the Access card.
- On the **Configuration** tab the action buttons sit right next to the file picker instead of being pushed to the far edge.
- On the **Recent log lines** card the **Auto refresh** switch and the **Refresh** button are centred on the same line.

## [1.6.18] — 2026-11-07

### Changed

- On the **Node** settings card the **Usage timezone** is a normal-width field beside **Node name** and **Log level**, and the traffic accounting switch has its own line.
- On the **UDP relay** card both switches span the full card and their toggles line up vertically; the **Resolve domain names (ATYP=domain)** label stays on one line.
- On the **IPv6 outbound** card the **Mode** select and the read-only **Source address** field sit side by side and have the same width as **Max UDP associations**; the separate **Interface** row is gone.
- On the **Configuration** tab the file picker is as wide as a settings field and the action buttons sit to its right.
- The **Configuration files** and **Recent log lines** cards are as tall as the browser window, so the editor and the log box use the free space on any screen.

## [1.6.17] — 2026-11-07

### Fixed

- The **Project** link in the Yggdrasil card stays on one line on a phone instead of breaking in the middle of the repository name.

## [1.6.16] — 2026-11-07

### Changed

- On a tablet the client and peer cards are packed into two columns, so a wide screen no longer shows one card per row with the other half empty.

## [1.6.15] — 2026-11-07

### Added

- The **Yggdrasil** card on the dashboard has a **Project** row linking to the yggdrasil-go repository.
- The **IPv6 outbound** settings card names the source address and the interface the exit uses for outbound IPv6 connections, or says that the host has no global IPv6 address.

### Changed

- On the **Node** settings card the traffic accounting switch sits next to the usage timezone instead of above it.
- The **Public URL** field of the Web interface card is read-only: the installer fills it, and a wrong value is fixed in the Configuration tab.
- A tablet gets the one-column layout: the paired dashboard cards stack, and the clients and peers tables become cards instead of squeezing nine columns into the viewport.
- Table headers no longer wrap, and a card header keeps its title on the baseline of the status text beside it, so the **Yggdrasil** heading lines up with **X-Node**.

## [1.6.14] — 2026-11-06

### Changed

- The **Yggdrasil peers** table on the dashboard shows the allowlist label next to the address of a connected client, so a phone is recognised by its name and not only by an IPv6 address.
- An inbound link carries a **client** badge in the Managed column, in the accent colour, instead of an empty cell.

## [1.6.13] — 2026-11-06

### Changed

- On the dashboard **System Info** and **Update** now sit directly under the X-Node/Yggdrasil pair, and the **Yggdrasil peers** table moved to the bottom of the page.

## [1.6.12] — 2026-11-06

### Changed

- On a phone narrower than 480 px the client action buttons wrap into three and two per row; on a wider screen they stay on one row.
- The web assets are revalidated on every load, so an upgrade shows the new interface without a hard refresh.

## [1.6.11] — 2026-11-06

### Added

- The dashboard has a **System Info** card left of **Update** with CPU and memory charts for the last 15 minutes. The daemon samples `/proc` every five seconds, so the history survives a page reload and starts empty after a restart.
- **Find peers** now reports how many peers the public catalogue contains, how many were checked and how many answered. The numbers update while the search runs.
- `/api/system` serves the CPU and memory history. On a non-Linux host the card says that the history is unavailable.

### Changed

- **Max UDP associations** and **UDP idle timeout** share one row on a desktop screen; a phone still stacks them.
- A manual peer no longer shows both `auto` and `manual`: the operator's peer is manual, and the automatic count no longer includes it.
- On a phone the action buttons of a client or an invite fill the card width evenly, and the "Actions" label is gone.
- On a phone a table row and its value are aligned on the same baseline instead of the value sitting lower than its label.

### Fixed

- A client suspended by the operator was reported as hitting the connection limit ("The exit refused 2 connection(s) at its limit of 256"), and the warning stayed after Resume. Suspension refusals are counted separately now, and `limitRefused` in the status API excludes both quota and suspension refusals.

## [1.6.10] — 2026-11-06

### Added

- `x-node update check` compares the running build with the latest GitHub release and `sudo x-node update upgrade` installs it: the archive for the machine is downloaded, its SHA-256 is checked against `SHA256SUMS.txt`, the new binary must report the expected version, and the previous executable is kept in `/var/backups`. Both commands accept `-json`.
- The dashboard has an **Update** card with the installed and latest versions, a manual re-check and a one-click upgrade. The upgrade goes through the root helper, so the web interface needs no root of its own.

### Changed

- The **Yggdrasil address** card opens Settings again instead of copying the address.
- **Find peers** shows a spinner while the catalogue probe runs and returns to its normal label when the probe finishes, without a page reload.
- The client details window no longer explains the Refusals counter.

### Fixed

- The peer probe button stayed on "Searching…" when the probe was already running as the page opened. The button now follows the daemon until the probe ends.

## [1.6.9] — 2026-11-06

### Added

- The Clients tab refreshes itself every five seconds while it is open, so a connection that starts or ends no longer needs a page reload or a tab switch.
- Each client row has **Disconnect all**, which closes every TCP connection and UDP association of that client without touching its allowlist entry.
- Each client row has **Suspend / Resume**. A suspended client stays in the allowlist with its counters, quota and token, but the exit closes its open connections and refuses new ones. The state is reported by the status API and shown by Y-Node in the exit card and in the notification.
- The dashboard **Today** and **This month** cards open a floating window with the traffic of every client and its share of the total.
- The Web interface settings have a **Compact** switch: on a desktop screen the interface becomes 25% narrower. The setting is stored on the server and is ignored on a phone, where the layout already fills the screen.

### Changed

- The quota watcher closes open TCP and UDP connections when a client reaches its daily or monthly cap. Previously the quota was checked only when a connection started, so a long download could keep running after the cap.
- The dashboard shows **Yggdrasil peers** between the X-Node/Yggdrasil pair and the Quotas/Web interface pair, which is now at the bottom.
- The **Yggdrasil address** card copies the address instead of opening Settings.
- Settings cards are packed into two independent columns on a desktop, so a short card is followed by the next one instead of a gap left by its taller neighbour. **Blocked ports** is a normal-width field and shares a row with **Dial timeout**.
- Both **Manual Yggdrasil peers** forms use the same width for the field and the button, and the peer probe asks for 25 spare candidates instead of 15.
- The Configuration and Logs text areas follow the browser height.
- The **Load** button is gone from Configuration: choosing a file loads it.
- Settings explains **Refusals** (connection-limit or quota refusals since the exit started) and **Dial timeout** (how long a destination may take to accept a TCP connection).

### Fixed

- The **Resolve domain names (ATYP=domain)** switch was squeezed by the flex layout and rendered as a stretched pill instead of a toggle.
- The web interface password is kept on any reinstall, not only when `install.sh --upgrade` is used, as long as `web.json` already exists.

## [1.6.8] — 2026-11-05

### Fixed

- `install.sh --upgrade` generated a new web interface password on every run and rewrote `/root/x-node-credentials.txt`, although the README promises that an upgrade keeps the password. The password is now kept when `web.json` already exists; the credentials file is only rewritten when a new password was set, either by the first installation or by `--web-password`.

## [1.6.7] — 2026-11-05

### Changed

- The client details open in a floating card next to the icon instead of expanding the table row. The card closes with its ×, with Escape or with a click anywhere outside it, and the icon is a drawn SVG instead of the ⓘ text glyph, which rendered without smoothing.
- Settings shows two cards per row on a wide screen and one per row on a phone.
- The peer probe asks for a dozen spare candidates (at least fifteen), so the manual peer picker offers about ten peers instead of four or five.

### Fixed

- The Yggdrasil card drew two separator lines above **Peer link**: the last table row and the block below it both had a border.
- The **Peer link** value is shown in full again; it wraps inside the card instead of being shortened to `key=…`.

## [1.6.6] — 2026-11-05

### Added

- The manual peer picker fills itself: opening the dashboard or Settings asks the supervisor for a catalogue probe when nothing has been probed yet, so the list is no longer empty until **Find peers** is pressed.

## [1.6.5] — 2026-11-05

### Changed

- The peering link on the dashboard is shown as `wss://host:443/ygg?key=…`, so it fits one line; the full URI stays in the copy button and the tooltip.

## [1.6.4] — 2026-11-05

### Changed

- The dashboard shows the peering link on one line: the 64-digit key is shortened in the middle, while the copy button and the tooltip keep the full URI.

## [1.6.3] — 2026-11-05

### Fixed

- An installation made before the binary was renamed kept `peerProbePath` pointing at `ygg-peerprobe`. The installer removed that file, the daemon fell back to it, and the probed peers arrived without their country and city, so the manual peer picker showed bare URIs. The installer now rewrites the path, removes the old binary, and the daemon falls back to `/usr/local/bin/x-node-peerprobe` when the configured file is missing.

## [1.6.2] — 2026-11-05

### Added

- Every client connection and UDP association in the log carries the client's label next to the Yggdrasil address, including the `UDP association closed` line.
- The web interface has a separate **Configuration** tab between Settings and Logs: it edits `config.json` and `yggdrasil.conf`, validates them, keeps a backup and restarts the services.
- Settings is split into cards with their own **Save** button, which appears only after something on that card has changed.
- The usage timezone is a list instead of a free-text field, and the open mode (`allowAll`) asks for confirmation with a warning.
- Manual Yggdrasil peers can be picked from the probed public candidates, with country, city and latency, and refreshed with **Find peers**.
- The dashboard shows the IPv6 source address, a legend for the traffic chart and a **Clients** tile that opens the Clients page.
- The client list shows live details (UDP, volume, destinations, refusals) in a popover behind the ⓘ icon.

### Changed

- A client row keeps the label next to the address and shows only the device, the app version and the registration time; the rest is in the popover.
- Limits are shown as separate client slots and connections instead of one summary line; **Max clients** moved from Access to Limits.
- UDP relay and IPv6 outbound are separate settings cards.
- Invite defaults (devices allowed and lifetime) live only on the Invites page; Settings no longer duplicates them.
- The QR code panel can be closed, and "Uses" is explained as the number of devices that may register with one invite.
- Quotas and the web interface block share a row on the dashboard.
- Form rows and table cells no longer overflow on phones.
- The README describes the Linux and Windows setup, `--public-host`, `--upgrade`, removal and the files in `/var/lib/x-node`.

### Fixed

- The app version of an already allowlisted client is updated when the app reconnects, instead of staying at the version from the first registration.
- Peer candidates keep the country and city reported by the probe.

## [1.6.1] — 2026-11-04

### Fixed

- The dashboard's restart and configuration buttons did not work: the daemon runs with `NoNewPrivileges=yes`, so the `sudo` rule installed for `x-node helper` was refused. The helper is now a separate root service, `x-node-helper.service`, on a unix socket that only the `x-node` group can open. The installer starts it when the web interface is enabled and the uninstaller removes it.

## [1.6.0] — 2026-11-04

### Added

- Per-client speed limits are one shared token bucket: every TCP connection and every UDP association of a client waits on the same pair, so ten parallel downloads cannot multiply the rate, and QUIC is shaped too.
- `/v1/status` reports the effective quota, the used volume and the split between connection-limit and quota refusals. The Y-Node app shows the limits and says "traffic quota exhausted" instead of blaming the connection limit.
- `x-node invite list` and `x-node invite remove` show and revoke the invites that are still usable. The token is stored next to its hash, so a lost QR code can be shown again.
- The web interface shows the QR code of every invite, copies the link or the token, and creates invites with a note.
- The Settings page can change the node name, the admin password, the public web URL, the configuration files and the manual Yggdrasil peers.
- The dashboard can restart `x-node` and `yggdrasil` and edit `config.json`/`yggdrasil.conf`, through the new internal `x-node helper` command. Every write is validated and backed up.
- Manual peers (`manualPeers`) are pinned: the supervisor keeps them on top of the automatic count and never replaces or trims them.
- The dashboard shows the node's own `wss://…/ygg?key=…` (or `tls://…`) peering link with a copy button and a hint on how to add it to another node.
- The dashboard reports everything `x-node clients` does: device name, app version, UDP datagrams and bytes, destinations and refusals.

### Changed

- Traffic is measured and displayed in decimal units: 1 MB = 1 000 000 bytes, 1 GB = 1 000 000 000 bytes. The `MiB`/`GiB`/`TiB` spellings keep the binary meaning for quotas written with them.
- Speed limits are set and shown in Mbit/s, the unit a speed test reports.
- The traffic chart is drawn in bit/s, is 25% taller and has a tooltip with the exact time and both rates; it also shows how old the data is.
- `x-node status` prints labelled blocks (Node, Yggdrasil, Access, Outbound, Web interface, Quotas, Live, Files) instead of a flat list.
- Every CLI table shows a client as `address (label)`.
- `x-node keygen` explains the private key, the public key and the derived address, and `-json` prints all three.
- `x-node web url` and the dashboard use `web.publicURL`, which the installer fills with the detected external address.
- `x-node -h` ends without an extra blank line.
- The web interface calls the service block "X-Node" instead of "Health" and aligns switches with the fields next to them.

### Fixed

- A client over its traffic quota is reported as a quota refusal, not as a connection-limit problem.
- `yggdrasil.conf` can be read by the web editor: the file belongs to the `yggdrasil` group, so the helper reads it instead of the service user.

## [1.5.2] — 2026-11-04

### Fixed

- `--upgrade` restarts the service, so the new binary actually runs. `systemctl enable --now` left an already running daemon untouched, and the node kept reporting the previous version after an upgrade.

## [1.5.1] — 2026-11-04

### Fixed

- The installer no longer restarts Yggdrasil on `--upgrade`: the configuration is not touched there, and a restart dropped every runtime peer and the connected clients for no reason. A fresh install still restarts it.
- The installer waits longer for the Yggdrasil address after a restart, so a slow start does not abort the installation.
- The `--migrate` and `--no-migrate` flags left over from the old name were removed; they were parsed but did nothing.

## [1.5.0] — 2026-11-04

### Added

- The dashboard chart now shows real traffic history: the daemon samples the counters every five seconds and keeps a day of samples, so the chart survives a page reload and offers 15 minutes, 1 hour, 6 hours and 24 hours.
- The dashboard lists every live Yggdrasil link with its address, direction, round-trip time, uptime and traffic, plus the node's own key, version, routing entries and subnet.
- Clients can be edited in the web interface: label, monthly and daily caps, speed limits and a traffic reset.
- The web interface adapts to phones: the sidebar becomes a drawer and tables turn into readable cards.

### Changed

- Quotas and Clients are one tab: the per-client editor and the default limits live together on **Clients**.
- The dashboard no longer shows "offline" when only the admin socket or a status helper fails; the health pill follows the daemon itself.
- The installer can be piped from `curl`: it downloads the matching release and continues from there, so installing is one command.
- Both peering transports use port 443 by default; the web interface stays reachable from the internet in both modes.
- The web interface is documented as the main management tool; the README was rewritten around installation, ports, clients and quotas.

### Fixed

- Public peers were counted twice: peers already present in `yggdrasil.conf` and the ones added through the admin socket appeared as separate links. The supervisor now adopts existing outbound peers instead of adding another copy, and re-adds managed peers after a Yggdrasil restart.

## [1.4.0] — 2026-11-03

First public release: SOCKS5 over Yggdrasil with TCP and UDP, IPv6 modes and Happy Eyeballs, invites and the allowlist, traffic accounting and quotas, the web interface, peer supervision, `x-node doctor` and the installer.

[1.6.1]: https://github.com/MrKsey/x-node/releases/tag/v1.6.1 [1.6.0]: https://github.com/MrKsey/x-node/releases/tag/v1.6.0 [1.5.2]: https://github.com/MrKsey/x-node/releases/tag/v1.5.2 [1.5.1]: https://github.com/MrKsey/x-node/releases/tag/v1.5.1 [1.5.0]: https://github.com/MrKsey/x-node/releases/tag/v1.5.0 [1.4.0]: https://github.com/MrKsey/x-node/releases/tag/v1.4.0
