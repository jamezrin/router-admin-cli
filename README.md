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

It reads most of what the panel shows, and can change port forwarding rules,
static DHCP leases and the settings of the local network.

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
| Any with [OpenWrt](https://openwrt.org) and LuCI | | 23.05 and 25.12, in virtual machines |

Other MitraStar HGU models may be detected, but are untested. They can
be read, and changed only with `--allow-untested`. The same goes for features
that were not tried yet, and for other firmware versions: `features` tells what
your router can do.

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
| `status` | Firmware, uptime, load, Ethernet ports |
| `fibre` | Signal levels of the fibre |
| `wan`, `lan` | Internet connections; LAN and DHCP settings |
| `wan show <name>` | One connection in detail: VLAN, MTU, DNS, PPPoE user |
| `wan tunnel`, `wan tunnel status` | Tunnel between IPv4 and IPv6 |
| `ddns`, `ddns status` | Dynamic DNS, and its last update |
| `lan aliases`, `lan ipv6` | Other addresses of the router; IPv6 on the LAN |
| `clients`, `leases` | Devices on the network and how they connect; static DHCP leases |
| `traffic`, `traffic sessions` | Bytes per interface; open NAT sessions per device |
| `routes` | Active routes |
| `routes static` | Static routes, IPv4 and IPv6 |
| `qos`, `qos scheduler` | Whether QoS is on, and how it chooses between queues |
| `qos classes`, `qos queues`, `qos shapers` | Which traffic goes first, and speed limits |
| `voip` | Registration, calls and phones of the phone service |
| `voip accounts`, `voip providers` | Phone numbers and the service they connect to, never the passwords |
| `voip phone`, `voip speed-dial` | Region and call service of the phones; short keys |
| `remote` | From where the router's own services answer: web panel, SSH, SNMP, DNS, ping |
| `logs` | System log, filtered by `--level` or `--category` |
| `ports`, `ports triggers` | Port forwarding rules, marking those made by UPnP; port triggers |
| `upnp`, `dmz`, `nat`, `nat sip-alg` | UPnP; the DMZ host; NAT loopback; SIP ALG |
| `ports ipv6` | Ports of devices open over IPv6 |
| `firewall`, `firewall policies`, `firewall dos` | Firewall, what it does by default, protection against floods |
| `firewall rules` | Rules of the IPv4 firewall, in order, also of one `--direction` |
| `firewall filters` | Devices blocked or allowed by MAC address |
| `parental` | Times at which devices are blocked |
| `ping <host>`, `traceroute <host>` | A test run from the router, not from your computer (`-6` for IPv6) |
| `system` | Settings of the admin panel |
| `logs settings` | What is logged and where it is sent |
| `firmware` | Firmware version; `firmware check <file>` tells if a file cannot be for your router |
| `record <dir>` | Saves the panel's pages without personal data, to help [add a router](#adding-a-router) |
| `features` | What this program can do with your router; the limits too with `--json` |
| `extra` | Features that only some routers have |
| `wifi radios`, `wifi networks`, `wifi stations` | WiFi details, with the keys only if you ask |
| `wifi wps`, `wifi filter`, `wifi schedule` | WPS; which devices may join; when the WiFi is off |

Add `--json` for scripts:

```sh
router-admin wifi stations --json | jq '.[] | select(.rssi_dbm < -70)'
```

### Choosing the router

`login` saves a router by name, and its password in the system keyring:

```sh
router-admin login   # once
router-admin status
router-admin login --router attic --host 192.168.1.2
router-admin status --router attic
```

Without `--router` the name is `default`, the router used when you choose none.
`logout` removes the saved password and keeps the router.

The first of these that is given decides the router:

1. `--router <name>`, which cannot be combined with `--host` except in `login`
2. `--host`
3. `ROUTER_HOST`
4. the saved router called `default`
5. `192.168.1.1`

And these, the password:

1. `--password-file`
2. `ROUTER_PASSWORD`
3. the system keyring, only for a saved router (1 or 4 above)
4. a prompt

Routers are saved in `router-admin/config.json`, inside `$XDG_CONFIG_HOME` or your
system's usual directory (`~/.config`, `~/Library/Application Support`,
`%AppData%`). You can edit it, but it never holds a password:

```json
{
  "routers": {
    "default": { "address": "http://192.168.1.1", "driver": "mitrastar" }
  }
}
```

### Passwords

The keyring is the Keychain on macOS, Credential Manager on Windows, and a Secret
Service such as GNOME Keyring or KWallet on Linux. Without one, `login` saves only
the router, and the other ways to give a password still work.

A saved password is only sent to the address, model and user name it was saved for.
This avoids sending it to another network's router by mistake, but a device that
imitates your router's login page can still fool it, as with a browser.

A rejected password is never retried. If it was a saved one, it is also removed
from the keyring.

Passwords and keys show as dots unless you add `--show-secrets`. To set one,
commands ask for it or read it from a file; never write it in the command.

### HTTPS

Routers sign their own certificate, which your system does not trust. For an
`https://` address, `login` shows its SHA-256 fingerprint and asks whether to trust
it:

```sh
router-admin login --host https://192.168.1.1
```

To be sure that it is your router, compare the fingerprint with the one that the
router itself has, or that your browser shows over a cable. The answer is saved in
the config file as `certificate`. From then on only that certificate is accepted,
whatever name or address it is for, or one that your system trusts.

If the router presents another one, commands stop before sending anything. That is
normal after a factory reset, but it is also what happens if another device
imitates your router. `login` shows both fingerprints and asks again.

Without a terminal, `login` needs the one you expect: `--fingerprint <sha256>`.
There is no option to skip the check, and `--host https://...` alone only works
with a certificate that your system trusts.

### Changing port rules

| Command | Does |
|---|---|
| `ports add` | Adds a rule (`--name`, `--target`, `--external`, `--internal`, `--protocol`, `--disabled`) |
| `ports edit <rule>` | Changes only the fields you give |
| `ports enable <rule>`, `ports disable <rule>` | Turns a rule on or off |
| `ports rm <rule>` | Removes a rule |

A rule is given by name or id.

### Changing NAT settings

| Command | Does |
|---|---|
| `upnp on`, `upnp off` | Lets devices open ports or not (`--notify`, `--port-forwarding`) |
| `nat sip-alg on`, `nat sip-alg off` | Turns SIP ALG on or off |
| `dmz set <ip>`, `dmz off` | Exposes **every port** of a device to the Internet, or none |

### Port triggers and NAT

| Command | Does |
|---|---|
| `ports triggers add` | Opens ports (`--open`) to the device that connects to others (`--trigger`), with a `--name`, `--trigger-protocol`, `--open-protocol` and `--disabled` |
| `ports triggers edit`, `enable`, `disable`, `rm` | As for port rules |
| `nat set --loopback on`, `nat set --loopback off` | Lets devices at home use the public address of a forwarded port, or not |

MitraStar routers also have a NAT mode in which a connection follows fixed
address mappings: see `extra show nat-full-feature` and `extra show nat-mappings`.

### Changing static leases

| Command | Does |
|---|---|
| `leases add --mac <mac> --ip <ip>` | Always gives a device the same address (`--disabled` adds it turned off) |
| `leases edit <lease>` | Changes the `--mac` or `--ip` of a lease |
| `leases enable <lease>`, `leases disable <lease>` | Turns a lease on or off |
| `leases rm <lease>` | Removes a lease |
| `leases switch on`, `leases switch off` | Makes the router honour or ignore all leases |

A lease is given by MAC address, IP address or id. The address must be in the
router's DHCP range, or for OpenWrt in its network. MitraStar routers hold up to
8 leases, and may come with the switch off, in which case `leases` says so.

### OpenWrt

- It logs in as `root`, unless you save the router with `login --username`.
- If nothing confirms a change within 30 seconds, because it cut the connection
  or this program was stopped, the router undoes it.
- Options of a rule or lease that this program does not know are kept. Comments
  in the configuration files are not: OpenWrt drops them on any change, as with
  LuCI.
- `ports` shows in `RESTRICTION` what else limits a rule. It cannot be changed.
- `leases` also shows those with several MAC addresses, with a DUID, only for a
  name or without an address. Their `--ip` can be changed, but `--mac` only if a
  single MAC address identifies the device.
- `lan` shows the network called `lan` first, and then the other local ones that
  are up and have a static address, such as one for guests. With `--json` they are
  in `others`.
- OpenWrt does not let programs log out: it ends their session after five idle
  minutes.
- At `http://`, as in LuCI, the password travels unencrypted. With the package
  `luci-ssl` it also answers at `https://`: see [HTTPS](#https). To get the
  fingerprint of the certificate that it made, run `sha256sum /etc/uhttpd.crt` on
  the router.

### Changing who can reach the router

| Command | Does |
|---|---|
| `remote set <service>` | Changes from where a service answers (`--from lan`, `wan`, `both` or `none`), its `--port` and its `--trusted` addresses |
| `remote switch on`, `remote switch off` | Turns the general switch of remote management on or off |

`--trusted` takes addresses and ranges, such as
`192.168.1.10,192.168.1.20-192.168.1.30`, or `any`. MitraStar routers hold up to
4 of them for each service.

Opening a service to the Internet gives a warning. Closing the web panel, `http`
or `https`, to your network would also lock this tool out, so `--yes` is not
enough for that: it needs `--allow-disconnect` too.

### Changing the phone

| Command | Does |
|---|---|
| `voip speed-dial set <key> <number>` | Sets a key, with an optional `--name` |
| `voip speed-dial rm <key>`, `voip speed-dial clear` | Empties one key, or all |
| `voip phone set` | Changes the `--region`, which restarts the router, or the `--call-service` |

### Changing security settings

| Command | Does |
|---|---|
| `firewall on`, `firewall off` | Turns the firewall on or off |
| `firewall dos on`, `firewall dos off` | Turns the protection against floods on or off |
| `firewall dos limits` | Changes its limits (`--tcp`, `--udp`, `--icmp`, `--icmp-redirect`, `--log`) |
| `firewall rules add` | Adds a rule (`--direction`, `--name`, `--action`, `--protocol`, `--icmp-type`, `--source`, `--source-port`, `--dest`, `--dest-port`, `--reject-with`), last or at a `--position` |
| `firewall rules edit <rule>` | Changes the given fields of a rule, also with `enable`, `disable` and `rm` |
| `firewall filters add --mac <mac>` | Adds a device to the list, which can also be changed with `edit`, `enable`, `disable` and `rm` |
| `firewall filters mode off\|deny\|allow` | Ignores the list, blocks its devices, or blocks all the others |
| `parental add` | Blocks a device at certain times (`--device`, `--days`, `--from`, `--to`, `--name`) |
| `parental rm <rule>` | Removes a rule |
| `ports ipv6 add` | Opens a port of a device over IPv6 (`--name`, `--target`, `--port`, `--protocol`), also with `edit`, `enable`, `disable` and `rm` |

Changes that expose your network or may block your own computer say so before
asking. MitraStar routers have some limits of their own:

- Firewall rules cannot be moved: remove one and add it at another `--position`.
  Those that came with the router may be what your operator uses to manage it.
- `firewall rules` takes some seconds, as the router shows one direction at a
  time. IPv6 rules are only in `ports ipv6`.
- The filter mode is saved together with a filter, so add one first. They refuse
  the `allow` mode unless your own computer is in the list.
- An IPv6 port rule can only be turned on or off: to change it, remove it and
  add it again.
- A parental control rule cannot be edited, nor go past midnight: use one rule
  until 23:59 and another from 00:00.

### Backup and restore

| Command | Does |
|---|---|
| `backup -o router.cfg` | Saves the settings to a file, and what router they came from to `router.cfg.json` |
| `restore router.cfg` | Goes back to them and restarts the router |
| `factory-reset` | Erases all settings, maybe also those of the operator |

A backup has your passwords, so only you can read the file. `restore` refuses
one that was changed, that lacks its `.json` file, or that is of another model or
firmware. `restore` and `factory-reset` have no `--yes`: type the name of the
command to confirm, or give it with `--confirm`.

### Changing the router itself

| Command | Does |
|---|---|
| `reboot` | Restarts the router and waits until it is back |
| `password` | Changes the password, and logs in once to verify it |
| `system set --session-timeout 10m` | Changes when an idle session ends |
| `logs set --server 192.168.1.10` | Also sends the log to a syslog server. Other flags set the level of each category and the emails |
| `logs export -o router.log`, `logs clear`, `logs email` | Saves the log, erases it or sends it now |

This program does not upgrade the firmware: MitraStar routers do not say whether
a file is for their model, and a wrong one could leave them useless.

### Changing the Internet connection

| Command | Does |
|---|---|
| `wan reconnect [name]` | Restarts the connection, for example to get another address |
| `wan edit <name>` | Changes only the fields you give (`--vlan`, `--priority`, `--mtu`, `--mru`, `--nat`, `--ip-version`, `--dns`, `--user`, `--ppp-password`) |
| `wan enable <name>`, `wan disable <name>` | Turns a connection on or off |
| `wan tunnel set` | Configures the tunnel (`--type`, `--name`, `--prefix`, `--ipv4-mask-len`, `--relay`, `--remote`) |
| `wan tunnel on`, `wan tunnel off` | Turns it on or off |
| `ddns set` | Configures dynamic DNS (`--provider`, `--hostname`, `--user`, `--ddns-password`, `--interface`, `--ipv6`) |
| `ddns on`, `ddns off` | Turns it on or off |

A wrong value in `wan edit` cuts the Internet, the phone or the TV until you undo
it. You can still reach the router from your network. Save a backup of its
settings and the output of `wan show` first.

### Changing the local network

| Command | Does |
|---|---|
| `lan set` | Changes the router's address (`--ip 192.168.1.1/24`), the DHCP range (`--pool <first>-<last>`), `--lease-time` and `--dns` (`isp`, `router`, `none` or one or two addresses) |
| `lan dhcp on --pool <first>-<last>` | Makes the router give addresses to the devices |
| `lan dhcp off` | Stops it, as when another device does it |
| `lan dhcp relay <server>` | Passes the requests to another DHCP server |
| `lan aliases add --ip 192.168.2.1/24` | Gives the router another address, for devices of another network. There are also `edit`, `enable`, `disable` and `rm` |
| `lan ipv6 on`, `lan ipv6 off` | Turns IPv6 on or off on the LAN |
| `lan ipv6 set` | Changes the prefix, the router's addresses, DHCPv6 and the router announcements: see `lan ipv6 set --help` |
| `clients rename <mac> <name>` | Changes the name that the router shows for a device |

With another address, the router moves: devices lose their connection until they
get an address in the new network, and from then on you need `--host`. The DHCP
range moves with it, and static leases and port rules may need changes.

`clients` takes a device as wired if it is not among the WiFi stations of the
router, so one behind another access point is wired too.

MitraStar routers have a single alias, and their DHCP range has up to 254
addresses that only differ in the last number.

### Changing the WiFi

| Command | Does |
|---|---|
| `wifi set <network>` | Changes the `--name`, `--key`, `--security`, `--hidden` or `--isolated` of a network. MitraStar routers ignore this while it is off: add `--enable` |
| `wifi enable <network>`, `wifi disable <network>` | Turns a network on or off |
| `wifi key <network>` | Shows the key, with `--show` |
| `wifi radio <band>` | Changes the `--channel`, `--width`, `--mode` or `--power` of a radio, or turns it on or off with `--enable` and `--disable` |
| `wifi wps on`, `wifi wps off` | Turns WPS on or off on a `--band`; `wifi wps` shows it |
| `wifi wps pair` | Lets a device join, like the WPS button |
| `wifi filter mode <network> <mode>` | `allow` lets only the devices of the list join, `deny` keeps them out, `off` ignores it |
| `wifi filter add <network> <mac>`, `wifi filter rm <network> <mac>` | Changes the list; `wifi filter devices` shows it |
| `wifi schedule add --days mon-fri --from 01:00 --to 07:00` | Adds a time when the WiFi is off; `wifi schedule` lists them |
| `wifi schedule edit <time>`, `wifi schedule rm <time>` | Changes or removes a time. On MitraStar routers, remove them in the web panel |
| `wifi schedule enable <time>`, `wifi schedule disable <time>` | Turns a time on or off |
| `wifi schedule switch on`, `wifi schedule switch off` | Makes the router honour or ignore them all; with `--force`, even if the WiFi is in use |

MitraStar routers also have `extra set wifi-advanced-2.4` and
`extra set wifi-advanced-5`, with settings such as `beamforming=yes`.

A network is given by name or id. If two bands share the name, add `--band 2.4`
or `--band 5`: each command changes only one.

These changes cut the WiFi for a while. If this computer uses it, the program
says whether you may be locked out.

### Extra features

Some features belong to one family of routers. `extra` lists those of yours, and
works in the same way for all of them:

```sh
router-admin extra fields <name>                 # what it has
router-admin extra show <name>
router-admin extra set <name> field=value        # a setting
router-admin extra add <name> field=value ...    # a list, and also edit and rm
router-admin extra run <name> field=value        # an action
```

For a secret, write only its name to be asked for it, or `name=@file`.

MitraStar routers have:

| Name | What it is |
|---|---|
| `conditional-pools` | The two DHCP ranges for devices that send some vendor id, such as TV decoders. They cannot be added or removed, only changed or turned off with `enabled=no`, which may erase the range |
| `connection-mode` | Several devices, only one, or a bridge |
| `dns-routes` | Domains whose traffic goes through one connection |
| `gpon-password` | Identifies the router on the fibre network. Useful when replacing the router |
| `multicast` | IGMP, snooping and quick leave, which the operator's TV depends on |
| `nat-full-feature`, `nat-mappings` | NAT with fixed address mappings |
| `pppoe-passthrough` | Lets devices start their own PPPoE connections |
| `rip` | RIP routing on the local network |
| `snmp` | Communities, trap addresses and SNMPv3 user. `remote set snmp` turns SNMP on |
| `wifi-advanced-2.4`, `wifi-advanced-5` | Fine settings of each radio |

Secrets are shown as dots unless you add `--show-secrets`.

```sh
router-admin extra show gpon-password --show-secrets
router-admin extra set gpon-password password        # asks for it
```

A wrong GPON password cuts the fibre connection, with the Internet, TV and
phone, until you set the old one again. Keep a copy of it before changing it.

### Changing static routes

| Command | Does |
|---|---|
| `routes add <network>` | Adds a route (`--via` its gateway, `--dev` its interface, `--metric`) |
| `routes edit <route>` | Changes only the fields you give, and `--to` the destination |
| `routes rm <route>` | Removes a route |

A route is given by destination or id. Routes that cover the LAN, or a part of
it, are refused: they could make the router unreachable.

MitraStar routers can also send the traffic of a domain through one connection:

```sh
router-admin extra add dns-routes domain=example.com netmask=255.255.255.255 interface=Internet
```

### Changing QoS

| Command | Does |
|---|---|
| `qos on`, `qos off`, `qos upstream <kbps or auto>` | General settings |
| `qos scheduler strict`, `qos scheduler weighted` | How the router chooses between queues |
| `qos queues`, `qos shapers`, `qos classes` + `add`, `edit`, `rm`, `enable`, `disable` | Changes a list |
| `qos classes move <class> <position>` | The first class that matches a packet wins |

```sh
router-admin qos queues add --name voice --priority 7
# With the weighted scheduler, queues have a weight instead
router-admin qos queues add --name voice --weight 10
router-admin qos classes add --name calls --queue voice --ether-type ipv4 --protocol udp --dest-port 5060-5061
```

### How changes are made

Each command shows the change and asks first; use `--dry-run` to only check it,
or `--yes` to skip the question in scripts.

After writing, the settings are read back to confirm the change, and that no
other rule or lease of the list was affected. Writes are never retried.

Some changes restart the router or its network, or move it to another address.
The program then waits, logs in again and checks the result. If a change may
lock you out, `--yes` also needs `--allow-disconnect`.

## Adding a router

`router-admin record <dir>` saves the pages of a panel that a driver knows, with
names, addresses, serial numbers and keys replaced by made-up values. It never
writes the original pages to disk. Anything not recognised as harmless is
replaced, but review the files before sharing them: a name made only of words
that panels use, such as "Guest", or a number of up to four digits may remain
where nothing tells what it is.

- `router/` defines the features and data types, with no knowledge of any model.
- `drivers/<family>/` implements them for routers that share a protocol. Leave a
  feature nil if the router lacks it. A family is not an ISP: Movistar's Askey
  and MitraStar routers have nothing in common.
- [Adding a feature](docs/adding-a-feature.md) explains where a feature belongs
  and what to write. Mark writes as untested until they were tried on real
  hardware.
- `cmd/router-admin` lists the drivers.
- `router/drivertest` checks what every driver must do, such as logging out, never
  retrying a password or a write, and noticing ignored writes. Call it from the
  driver's tests with a fake router.
- `router.Endpoint` decides which certificates to trust. Drivers must connect with
  its `Transport`.

Drivers must return an error when a page no longer looks as expected, rather
than empty data. Test them against pages in `testdata/`: get them with `record`,
trim them to what the test needs, and check that nothing personal is left.
