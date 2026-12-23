# ws-config

Export Windscribe HTTPS proxy profiles from Google Chrome on Linux and Windows for **Throne**, **Mihomo (Clash Meta)** and **sing-box**. Choose the current Windscribe location or benchmark all eligible servers and start with the fastest confirmed one.

[Latest release](https://github.com/mahdiabedian/ws-config/releases/latest) · [Builds](https://github.com/mahdiabedian/ws-config/actions/workflows/build.yml) · [Release workflow](https://github.com/mahdiabedian/ws-config/actions/workflows/release.yml)

> **Keep the generated profiles private.** They contain your Windscribe proxy username and password in plain text. Keep them out of source control, public links and online configuration converters.

## Installation

Use a writable private directory (on Windows, pick a folder under your user profile). Sign in to the Windscribe extension in Chrome's **Default** profile and open the location list to refresh the local server catalog. You can run ws-config without root/administrator privileges or the Windscribe desktop app.

### Linux

Download the archive for your CPU and `SHA256SUMS` from [Releases](https://github.com/mahdiabedian/ws-config/releases/latest), or use the following commands with an authenticated GitHub CLI. Use `amd64` for x86-64 or `arm64` for AArch64.

```sh
arch=amd64
gh release download --repo mahdiabedian/ws-config \
  --pattern "ws-config-linux-$arch.tar.gz" --pattern SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf "ws-config-linux-$arch.tar.gz"
./ws-config -h
```

Check that the archive reports `OK` before extracting it. Each archive contains the executable and this README.

### Windows

Download the `.zip` archive for your CPU and `SHA256SUMS` from [Releases](https://github.com/mahdiabedian/ws-config/releases/latest), or run the following commands in PowerShell with an authenticated GitHub CLI. Use `amd64` for x86-64 or `arm64` for ARM64.

```powershell
$arch = "amd64"
$archive = "ws-config-windows-$arch.zip"
gh release download --repo mahdiabedian/ws-config `
  --pattern $archive --pattern SHA256SUMS
$expected = (Select-String -Path SHA256SUMS -Pattern "\s\*?$([regex]::Escape($archive))$" | Select-Object -First 1).Line.Split(" ", [System.StringSplitOptions]::RemoveEmptyEntries)[0]
$actual = (Get-FileHash $archive -Algorithm SHA256).Hash
if (-not $expected -or $actual -ne $expected) { throw "Checksum mismatch for $archive" }
Expand-Archive -Path $archive -DestinationPath . -Force
.\ws-config.exe -h
```

Confirm the checksum passes before extracting. Each archive contains `ws-config.exe` and this README.

## Quick start

On Windows, replace `./ws-config` with `.\ws-config.exe` in the commands below.

For a single location, select it in Chrome and connect once. If the extension is off, the tool uses the last saved location.

```sh
./ws-config -export
```

To test every eligible server and select up to five winners, run the following command. The default benchmark uses about 61 MiB of download samples for 367 servers, plus connection overhead.

```sh
./ws-config -all
```

Find the generated files in `private/` next to the executable. Running the same command again replaces its previous output.

| Profile | Throne servers | Mihomo | sing-box |
| --- | --- | --- | --- |
| Fastest confirmed servers | `windscribe-best-throne.json` | `windscribe-best-mihomo.yaml` | `windscribe-best-sing-box.json` |
| All eligible servers | `windscribe-all-throne.json` | `windscribe-all-mihomo.yaml` | `windscribe-all-sing-box.json` |
| Current location | `windscribe-throne.json` | `windscribe-mihomo.yaml` | `windscribe-sing-box.json` |

### Throne and TUN mode

If the benchmark succeeds but Throne times out looking up proxy hosts, import `windscribe-best-ip-throne.json` into a separate group. A successful `-all` benchmark creates this extra list for winners with a usable IP address. Each entry connects to the IP used by the last successful final download and keeps the original hostname for TLS verification. Run the benchmark again if the addresses change. This file is separate from the hostname list and contains the same private login.

Throne imports server lists and routing profiles separately. Every successful export includes three routing options. You only need to import the routing profile once.

1. Import **one** `*-throne.json` server list into a new group in Throne. You can also paste its contents into the profile list. Select the first entry in the ranked list for the fastest confirmed server. If you already have the servers, skip this step.
2. For TUN mode, copy the contents of **one** routing file below. Open **Routing Settings → Routing → Routing Profiles → Import**, confirm the import and select the new profile.
3. Save and reconnect. Throne manages its own listener ports. When switching to another VPN, restore your previous routing profile if you need UDP.

| Routing file | Behavior |
| --- | --- |
| `throne-route.json` | **Windscribe TCP** uses Throne DNS, rejects UDP and sends TCP to the selected proxy. It adds no direct exceptions. |
| `throne-route-ir.json` | **Windscribe TCP - Bypass Iran** also routes private networks and traffic matching `geoip-ir` or `geosite-ir` directly, including UDP. Requires those rule sets in Throne. |
| `throne-route-ir-doh.json` | **Windscribe TCP - Bypass Iran (DoH)** keeps the same bypass rules and uses Google DNS over HTTPS (`https://8.8.8.8/dns-query`) through the proxy for remote queries. Direct DNS uses `localhost`. These settings apply only to this routing profile. |

These are separate profiles. They do not merge existing custom rules. All three handle DNS first and reject remaining UDP before it reaches the HTTPS proxy. This allows apps that support TCP fallback to retry when QUIC fails. UDP-only traffic outside the direct exceptions will fail. Importing the server list alone leaves Throne's routing unchanged.

### Mihomo and sing-box

Import one profile for your client. Start the client and point your apps at **127.0.0.1:17890** over HTTP or SOCKS5. Only one client can listen on that port at a time. Test the connection with curl.

```sh
curl --noproxy '' --proxy socks5h://127.0.0.1:17890 -I https://example.com/
```

The ranked profiles put the fastest confirmed server first in the **Windscribe** selector. Reload the profile after a new benchmark. If your client remembers an earlier choice, select the first server manually. The full catalog includes servers that failed a test.

These profiles handle TCP traffic from apps configured to use the proxy. They leave system DNS, browser settings, TUN and UDP routing unchanged. Your system must be able to resolve the Windscribe proxy hostnames.

## Commands

| Goal | Command |
| --- | --- |
| Export all servers without network tests | `./ws-config -all -skip-test` |
| Select up to ten winners | `./ws-config -all -top 10` |
| Reduce sample sizes and concurrency | `./ws-config -all -workers 2 -quick-kib 32 -final-kib 256` |
| Change the local listening port | `./ws-config -export -port 17891` |
| Try the matching Windscribe hostname on port 443 | `./ws-config -export -windscribe-hosts -proxy-port 443` |
| Benchmark the alternate hostnames on port 9443 | `./ws-config -all -windscribe-hosts -proxy-port 9443` |

The `-skip-test` option preserves the previous winners and speed report. The `-port` option sets the local port for Mihomo and sing-box in both export modes. The upstream port comes from the extension unless you set `-proxy-port` to [443 or 9443](https://windscribe.com/knowledge-base/articles/browser-extension-cannot-connect-%28proxy-failure%29).

If several `*.totallyacdn.com` servers resolve to the same private IP and connections are refused, try `-windscribe-hosts`. This replaces the domain with `windscribe.com` while keeping the node label. It uses the new name for DNS, TLS verification and the benchmark. Availability varies by server and network. Neither flag changes Chrome settings. Reimport the generated profiles into your client after changing either option.

## How rankings work

1. **Read the catalog.** The tool reads a snapshot of the extension's local settings in memory. It skips inactive regions, groups outside your plan, empty groups and duplicate hosts.
2. **Screen servers.** Up to six workers each download 128 KiB per server through its HTTPS proxy. Each sample starts with a one-byte request to [Cloudflare Speed Test](https://github.com/cloudflare/speedtest). The report records that request's elapsed time as `connect_ms`, including connection setup. The next request measures download speed in Mbps. Both requests must finish within ten seconds and return HTTP 200 with the expected byte counts.
3. **Retest finalists.** Up to three times the requested number of winners advance. By default, the 15 fastest candidates each get two sequential 512 KiB downloads. The second round reverses the order. Both downloads must succeed. The tool ranks finalists by mean speed and breaks ties using the initial connection time.

Open `private/speed.csv` for the results. The report contains no proxy credentials. The `screened` status marks a successful initial test, `confirmed` marks two successful final tests, and `selected` identifies the winners. If no server qualifies, the tool updates the report and keeps previous profiles intact.

Rankings reflect current network conditions and the path to Cloudflare. Pause competing downloads or reduce `-workers` for more consistent measurements. Press Ctrl+C to cancel. Tests run only when requested.

## Troubleshooting

- **Missing settings or empty catalog** — Check the Chrome Default profile, sign in and open the extension's location list. Retry after a few seconds if Chrome was updating its settings.
- **Proxy HTTP 407** — Reconnect the extension, sign in again if needed and regenerate the profile.
- **Throne times out while the benchmark works** — Check whether Throne's Direct DNS can resolve the proxy hostname on your network. Try the IP list above or use `localhost` for Direct DNS if the system resolver works. Remote DNS handles destinations through the tunnel and can also time out when the proxy hostname lookup fails.
- **Port already in use** — Stop the other client or choose another local port with `-port`.

Tested with Windscribe for Chrome 4.3.2, Throne 1.4.6, Mihomo 1.19.35 and sing-box 1.14.10. Changes to the extension's local storage format or server names may require an update.

## Build and release

With Go 1.22 or newer, run the tests and build locally.

```sh
go test ./...
go build -trimpath -o ws-config .
```

Pull requests and pushes to `main` run checks and tests on Linux and Windows with synthetic data, then build Linux and Windows AMD64 and ARM64 archives. Download the `ws-config-packages` artifact from a successful Actions run to try a development build. Personal profiles are generated locally.

To publish a release, push a new tag matching `vMAJOR.MINOR.PATCH` from the intended commit. For example, replace the version below with the next unused version.

```sh
version=v0.2.1
git tag -a "$version" -m "ws-config $version"
git push origin "$version"
```

The release workflow runs the same checks and builds on the tagged commit, verifies the archives and publishes all Linux and Windows packages plus `SHA256SUMS` to GitHub Releases.

## References

This is an independent project. See the [Windscribe browser extension](https://github.com/Windscribe/browser-extension-mv3), [Throne](https://github.com/throneproj/Throne), [Mihomo HTTP proxy configuration](https://wiki.metacubex.one/en/config/proxies/http/) and [sing-box HTTP outbound configuration](https://sing-box.sagernet.org/configuration/outbound/http/).
