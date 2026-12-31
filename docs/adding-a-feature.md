# Adding a feature

## Where it belongs

1. **Common feature**: most home routers have it, such as WiFi networks or a
   reboot. It is a field of an area of `router.Router`, with its own command.
2. **Limit**: the feature is common but routers accept different values, such as
   the number of leases. The driver returns them as data from `Limits`. The CLI
   never asks which model it is.
3. **Extension**: only one family has it, such as a GPON password. The driver
   wraps it with `router.ExtendSetting` or similar, and the `extra` command uses
   it. Make it common when a second family offers the same.

`router/` and `internal/cli/` never import a driver or name a brand.

## Which type

| Interface | For | Users call |
|---|---|---|
| `Reader[T]`, `Lister[T]` | Reading a value or a list | `Get`, `List` |
| `Setting[T]`, `Editor[T]` | Changing them | `Plan`/`PlanSetting`, or `Save`/`SaveSetting` |
| `Action[In, Out]` | Doing something once, such as a ping. `emit` streams the results. Confirmed unless it implements `Harmless` | `PlanRun` or `Run` |
| `Downloader`, `Uploader` | Files | `Download`; `PlanUpload` or `Upload` |

## Files to add

| File | Content |
|---|---|
| `router/<feature>.go` | Data type, with `json` tags |
| `drivers/<family>/<feature>.go` | Reading and writing it |
| `internal/cli/<feature>.go` | Command and table |

Then add one entry in each list, in its sorted place:

- the area in `router/feature.go`, with a blank line around it and a tag that is
  the name of its command: `feature:"wifi networks"`;
- `newRouter` in `drivers/mitrastar/router.go`;
- the commands in `internal/cli/cli.go`, or in `wifi.go` for its subcommands.

An extension needs only the driver file, a line in `extensions` of
`drivers/mitrastar/router.go`, and its name in `extensions` of the profile. Its
type is a struct whose fields say it all:

```go
type pool struct {
	ID    string     `json:"id"` // chosen by the router
	Start netip.Addr `json:"start" help:"first address"`
	Mode  string     `json:"mode" help:"who gets one" enum:"all,known"`
	Lease router.Duration `json:"lease"`
}
```

## Reading

- Use the methods of `page`, which keep the first error, and return `p.err`. A
  missing value is an error, never empty data. If you loop over rows, check that
  the table is there and that every row was read.
- Do not log in, retry or cache.
- List every page that is read in `pageNames` of `drivers/mitrastar/pages.go`, so
  that `record` saves it, unless reading it has side effects.

## Writing in the MitraStar driver

Embed a `writer`, made with the name of the feature:

```go
r.WiFi.Networks = networkEditor{d.writer("wifi networks")}
```

The name is the `feature` tag, or `"extra <name>"` for an extension.
`TestTestedNames` fails if it is another one.

- `Check` reports why the router would refuse the edit, including the rules that
  the page enforces in JavaScript. It never writes.
- `Apply` reads the page again, returns `router.ErrStale` if `Before` is no longer
  there, checks and posts once. Sharing a `prepare` method between both that
  returns the form keeps them equal: see `leases.go`.
- **Keep the fields that the user did not change.** Fill the form with every
  field the page has, then set only those that differ between `Before` and
  `After`. Refuse the edit if a field you do not know how to send is in use.
- Data types must compare well: normalise MAC addresses and names when reading,
  and leave out values that change by themselves. The CLI verifies a write by
  comparing what it reads back.
- A list whose order matters implements `Ordered()`. `Save` then verifies the
  order, and `Edit.At` is the position to insert at or move to.

### Untested writes

A write is untested until it was tried on the real router, and then restored.
Until then users need `--allow-untested`. **Do not add your feature to the
profile**: whoever tries it on the hardware adds its name to `tested`, under the
firmware, in `drivers/mitrastar/profile.go`.

### Warnings and lost connections

If a change has side effects, implement `Impact` and add the assertion, as a
wrong signature is otherwise only found when it runs:

```go
var _ router.Impacter[router.Edit[router.LAN]] = lanSetting{}

func (l lanSetting) Impact(ctx context.Context, e router.Edit[router.LAN]) (router.Impact, error) {
	if e.After.IP == e.Before.IP {
		return router.Impact{}, nil
	}
	return router.Impact{
		Warning:   "the router moves to " + e.After.IP.String(),
		Lockout:   true,
		Reconnect: &router.Reconnect{Address: e.After.IP},
	}, nil
}
```

- `Warning` is for anything the user should know, such as Internet being cut.
- `Lockout` is for changes after which the user may not reach the router.
- `Reconnect` is only for changes that end the session. The rest is done for you:
  waiting, logging in once more and verifying.
- `Final` is for a factory reset, which has no way back.
- `Reverts`, with a `Confirm` method, is for routers that undo a change unless it
  is confirmed.

### Secrets

Use `router.Secret`, in an exported field. It prints as dots everywhere.

- If the router does not send it back, read it as `router.HiddenSecret()`.
- To write it, call `Reveal`. If it returns false, the secret must stay as it is:
  send whatever the page sends for "unchanged", never an empty value.
- In the CLI, use `secretFlag`. Never take one from a flag value.

## In the CLI

| Helper | For |
|---|---|
| `getCmd`, `listCmd` | Showing a feature |
| `kind`, `addItem`, `replaceItem`, `removeCmd`, `toggleCmds` | Changing a list: see `ports.go` |
| `editSetting` | Changing a setting: see `leaseSwitchCmd` |
| `runAction` | An action |
| `downloadCmd`, `uploadCmd` | Files |

They provide `--json`, `--dry-run`, `--yes`, the warnings and the confirmation.

## Tests

- Saved pages, from `router-admin record`, go to `testdata/`. Check that they
  have nothing personal left. If you save them in another way, replace every
  name, address, serial, SSID and key with a made-up one first.
- `drivertest.Run` finds new features by itself. For a write, extend the fake
  router and call `RunEditor`, `RunSetting` or `RunAction`, with valid, stale and
  refused edits. `drivertest.Extension` finds an extension for them.
- Compare the exact form that is posted, and test that unchanged fields survive.
- Nothing sleeps in tests: `TestMain` replaces `wait.Sleep`.
- Tests never contact a real router.

Finally, document the command in the README.
