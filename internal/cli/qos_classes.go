package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

var classKind = kind[router.QoSClass]{
	noun: "class",
	pick: pickClasses,
	keys: func(c router.QoSClass) []string { return []string{c.ID, c.Name} },
	describe: func(c router.QoSClass) string {
		s := fmt.Sprintf("%s: %s to %s", c.Name, describeMatch(c.Match), c.Queue)
		if m := describeMark(c.Mark); m != "" {
			s += ", " + m
		}
		return s + ", " + enabledText(c.Enabled)
	},
}

func pickClasses(r *router.Router) router.Lister[router.QoSClass] { return r.QoS.Classes }

func describeMatch(m router.QoSMatch) string {
	return cmp.Or(classFlagsOf(&router.QoSClass{Match: m}).describe(matchFlags), "all traffic")
}

func describeMark(m router.QoSMark) string {
	return classFlagsOf(&router.QoSClass{Mark: m}).describe(markFlags)
}

func (a *app) qosClassesCmd() *cobra.Command {
	cmd := listCmd(a, "classes", "List and change which traffic goes to each queue, in order", pickClasses, func(v []router.QoSClass) [][]string {
		rows := [][]string{{"POSITION", "ID", "NAME", "TRAFFIC", "QUEUE", "CHANGES", "ENABLED"}}
		for i, c := range v {
			rows = append(rows, []string{strconv.Itoa(i + 1), c.ID, c.Name, describeMatch(c.Match), c.Queue, dash(describeMark(c.Mark)), yesNo(c.Enabled)})
		}
		return rows
	})
	cmd.Long = "List and change which traffic goes to each queue. The first class that matches a packet wins.\n\n" +
		"A criterion that starts with ! matches everything else, as in --dest-port '!80-90'."
	cmd.AddCommand(a.classAddCmd(), a.classEditCmd(), a.classMoveCmd(), removeCmd(a, classKind, "name or id"))
	cmd.AddCommand(toggleCmds(a, classKind, "name or id", func(c *router.QoSClass, on bool) { c.Enabled = on })...)
	return cmd
}

// classFlag is a flag and the field that it sets.
type classFlag struct {
	name, usage string
	get         func() string
	set         func(string)
}

type classFlags []classFlag

func stringFlag[S ~string](name, usage string, field *S) classFlag {
	return classFlag{name, usage, func() string { return string(*field) }, func(s string) { *field = S(s) }}
}

// The flags for the criteria and for the marks, by name.
var (
	matchFlags = []string{"from", "ether-type", "source-mac", "dest-mac", "source", "dest", "protocol", "source-port", "dest-port", "length", "dscp", "tcp-ack", "vlan", "vlan-priority"}
	markFlags  = []string{"set-dscp", "tag", "set-vlan", "set-vlan-priority"}
)

func classFlagsOf(c *router.QoSClass) classFlags {
	m, k := &c.Match, &c.Mark
	return classFlags{
		stringFlag("name", "name of the class", &c.Name),
		stringFlag("queue", "queue for the traffic", &c.Queue),
		stringFlag("from", "interface that the traffic comes from", &m.Interface),
		stringFlag("ether-type", "ipv4, ipv6, arp, pppoe-discovery, pppoe-session or 802.1q; most criteria need it", &m.EtherType),
		stringFlag("source-mac", "source MAC address, and a mask after a / if any", &m.SourceMAC),
		stringFlag("dest-mac", "destination MAC address", &m.DestinationMAC),
		stringFlag("source", "source IP address or network", &m.Source),
		stringFlag("dest", "destination IP address or network", &m.Destination),
		stringFlag("protocol", "tcp, udp or a protocol number", &m.Protocol),
		stringFlag("source-port", "source port or range", &m.SourcePort),
		stringFlag("dest-port", "destination port or range", &m.DestinationPort),
		stringFlag("length", "packet length or range, in bytes", &m.Length),
		stringFlag("dscp", "DSCP value or range", &m.DSCP),
		stringFlag("tcp-ack", "yes for TCP acknowledgements", &m.TCPACK),
		stringFlag("vlan", "VLAN", &m.VLAN),
		stringFlag("vlan-priority", "802.1p priority", &m.Priority),
		stringFlag("set-dscp", "new DSCP value", &k.DSCP),
		stringFlag("tag", "what to do with the VLAN tag: add, remark or remove", &k.Tag),
		stringFlag("set-vlan", "new VLAN", &k.VLAN),
		stringFlag("set-vlan-priority", "new 802.1p priority", &k.Priority),
	}
}

// describe writes the fields of some flags that have a value.
func (f classFlags) describe(names []string) string {
	var out []string
	for _, x := range f {
		if v := x.get(); v != "" && slices.Contains(names, x.name) {
			out = append(out, x.name+" "+v)
		}
	}
	return strings.Join(out, " ")
}

func registerClassFlags(cmd *cobra.Command) {
	for _, x := range classFlagsOf(&router.QoSClass{}) {
		cmd.Flags().String(x.name, "", x.usage)
	}
}

// applyClassFlags sets on c the fields whose flags were given. An empty flag
// removes a criterion.
func applyClassFlags(cmd *cobra.Command, c *router.QoSClass) (err error) {
	for _, x := range classFlagsOf(c) {
		if cmd.Flags().Changed(x.name) {
			v, err := cmd.Flags().GetString(x.name)
			if err != nil {
				return err
			}
			x.set(v)
		}
	}
	*c, err = c.Normalize()
	return err
}

func (a *app) classAddCmd() *cobra.Command {
	var (
		w        writeFlags
		disabled bool
		position int
	)
	cmd := &cobra.Command{
		Use: "add", Short: "Add a class", Args: cobra.NoArgs,
		Example: "  router-admin qos classes add --name calls --queue voice --ether-type ipv4 --protocol udp --dest-port 5060-5061",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := router.QoSClass{Enabled: !disabled}
			if err := applyClassFlags(cmd, &c); err != nil {
				return err
			}
			e := router.Edit[router.QoSClass]{After: &c}
			if cmd.Flags().Changed("position") {
				at := position - 1
				e.At = &at
			}
			return editItems(a, cmd, w, classKind, func([]router.QoSClass) (router.Edit[router.QoSClass], error) { return e, nil })
		},
	}
	registerClassFlags(cmd)
	cmd.Flags().BoolVar(&disabled, "disabled", false, "add the class turned off")
	cmd.Flags().IntVar(&position, "position", 0, "place in the list, from 1 (default last)")
	_ = cmd.MarkFlagRequired("name")
	_ = cmd.MarkFlagRequired("queue")
	return w.register(cmd)
}

func (a *app) classEditCmd() *cobra.Command {
	var w writeFlags
	cmd := &cobra.Command{
		Use: "edit <name or id>", Short: "Change the given fields of a class; an empty one removes a criterion", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replaceItem(a, cmd, w, classKind, args[0], func(c *router.QoSClass) error { return applyClassFlags(cmd, c) })
		},
	}
	registerClassFlags(cmd)
	names := []string{"name", "queue"}
	cmd.MarkFlagsOneRequired(append(append(names, matchFlags...), markFlags...)...)
	return w.register(cmd)
}

func (a *app) classMoveCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "move <name or id> <position>", Short: "Change the place of a class, from 1", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			position, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("%q is not a position", args[1])
			}
			return editItems(a, cmd, w, classKind, func(classes []router.QoSClass) (e router.Edit[router.QoSClass], err error) {
				c, err := classKind.find(classes, args[0])
				if err != nil {
					return e, err
				}
				e = router.Edit[router.QoSClass]{Before: &c, After: &c}
				if now := slices.Index(classes, c) + 1; now != position {
					at := position - 1
					e.At = &at
					fmt.Fprintf(cmd.ErrOrStderr(), "From position %d to %d:\n", now, position)
				}
				return e, nil
			})
		},
	})
}
