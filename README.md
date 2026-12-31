<img src="assets/icon.svg" width="64" height="64" alt="">

# router-admin-cli

Use your home router's admin panel from the terminal.

```console
$ router-admin detect
Vendor  MitraStar
Model   GPT-2742GX4X5 v6
Driver  mitrastar
Tested  yes
```

It reads most of what the panel shows, and can change port forwarding rules and
static DHCP leases.

```console
$ router-admin ports add --name web --target 192.168.1.50 --external 443 --internal 8443
+ web: TCP 443 -> 192.168.1.50 port 8443, enabled
Make this change? [y/N] y
Done. The router confirms the change.
```

## Supported routers

| Router | Sold as | Tested firmware |
|---|---|---|
| MitraStar GPT-2742GX4X5 v6 | Movistar Router Smart WiFi 6 Go | `GL_g2.5_100XNT0b23` |

Other MitraStar HGU models may be detected, but are untested and therefore
read-only.

## Install

Download the archive for your system from the
[releases](https://github.com/jamezrin/router-admin-cli/releases), if there is one
yet, and check it before unpacking:

```sh
sha256sum --ignore-missing -c checksums.txt   # macOS: shasum -a 256 --ignore-missing -c
tar xzf router-admin-cli_*.tar.gz router-admin
install router-admin ~/.local/bin/
```

Or build it from a clone of this repository, with Go:

```sh
go install ./cmd/router-admin
```

`router-admin --version` tells which one you have.

### Shell completion

```sh
# Bash, with the bash-completion package
mkdir -p ~/.local/share/bash-completion/completions
router-admin completion bash > ~/.local/share/bash-completion/completions/router-admin

# Zsh: any directory of $fpath, before compinit runs
router-admin completion zsh > "${fpath[1]}/_router-admin"

# Fish
router-admin completion fish > ~/.config/fish/completions/router-admin.fish
```

In PowerShell, add this to your `$PROFILE`:

```powershell
router-admin completion powershell | Out-String | Invoke-Expression
```

## Usage

| Command | Shows |
|---|---|
| `detect` | Router model, without logging in |
| `status` | Firmware, uptime, load, fibre levels, Ethernet ports |
| `wan`, `lan` | Internet connections; LAN and DHCP settings |
| `clients`, `leases` | Devices on the network; static DHCP leases |
| `traffic` | Bytes per interface |
| `ports` | Port forwarding rules |
| `wifi radios`, `wifi networks`, `wifi stations` | WiFi details, never the keys |

Add `--json` for scripts:

```sh
router-admin wifi stations --json | jq '.[] | select(.rssi_dbm < -70)'
```

The router is `192.168.1.1` unless you set `--host` or `ROUTER_HOST`. The
password comes from `--password-file`, `ROUTER_PASSWORD` or a prompt. A rejected
password is never retried.

### Changing port rules

| Command | Does |
|---|---|
| `ports add` | Adds a rule (`--name`, `--target`, `--external`, `--internal`, `--protocol`, `--disabled`) |
| `ports edit <rule>` | Changes only the fields you give |
| `ports enable <rule>`, `ports disable <rule>` | Turns a rule on or off |
| `ports rm <rule>` | Removes a rule |

A rule is given by name or id.

### Changing static leases

| Command | Does |
|---|---|
| `leases add --mac <mac> --ip <ip>` | Always gives a device the same address (`--disabled` adds it turned off) |
| `leases edit <lease>` | Changes the `--mac` or `--ip` of a lease |
| `leases enable <lease>`, `leases disable <lease>` | Turns a lease on or off |
| `leases rm <lease>` | Removes a lease |
| `leases switch on`, `leases switch off` | Makes the router honour or ignore all leases |

A lease is given by MAC address, IP address or id. The address must be in the
router's DHCP range. MitraStar routers hold up to 8 leases, and may come with the
switch off, in which case `leases` says so.

### How changes are made

Each command shows the change and asks first; use `--dry-run` to only check it,
or `--yes` to skip the question in scripts.

After writing, the settings are read back to confirm the change, and that no
other rule or lease of the list was affected. Writes are never retried.

## Adding a router

- `router/` defines the features and data types, with no knowledge of any model.
- `drivers/<family>/` implements them for routers that share a protocol. Leave a
  feature nil if the router lacks it. A family is not an ISP: Movistar's Askey
  and MitraStar routers have nothing in common.
- Lists that can be changed implement `router.Editor`, and single values
  `router.Setting`. Leave a model read-only
  until its writes were tried on real hardware.
- `cmd/router-admin` lists the drivers.
- `router/drivertest` checks what every driver must do, such as logging out, never
  retrying a password or a write, and noticing ignored writes. Call it from the
  driver's tests with a fake router.

Drivers must return an error when a page no longer looks as expected, rather
than empty data. Test them against saved pages in `testdata/`, and replace every
name, address, serial number and key before committing one.
