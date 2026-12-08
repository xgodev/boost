package inject

import (
	"fmt"
	"go/ast"
	"go/parser"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/xgodev/boost/annotation"
	"github.com/xgodev/boost/extra/graph"
	"github.com/xgodev/boost/model/errors"
)

// ClientFactory is a client type inject builds through its boost factory
// when an @Inject parameter asks for it.
type ClientFactory struct {
	Path       string                  // import path of the client type's package
	Type       string                  // name of the client type, always used as a pointer
	Package    string                  // name of the client type's package ("resty", "redis", "mongo")
	Build      string                  // factory import path + "." + the ...WithConfigPath constructor
	Root       string                  // config root of the factory
	Plugins    map[string]ClientPlugin // by name: the last segment of the plugin's config root
	Constraint string                  // build constraint the client needs ("cgo"), "" when it builds anywhere
	Close      bool                    // the generated module closes the client when the app stops
	// Drivers are the factories that build the type, by name, when there is
	// more than one (*sql.DB through godror or pgx): the @Inject of the
	// client names one with drivers=, which sets Build and Root.
	Drivers map[string]ClientDriver
}

// ClientDriver is one of the factories of a client type built by several.
type ClientDriver struct {
	Build string // factory import path + "." + the ...WithConfigPath constructor
	Root  string // config root of the factory
}

// ClientPlugin is a plugin of a client factory. The value of its constructor
// registers itself through its Register method, or the method named by
// Register when the factory takes a plugin of another shape.
type ClientPlugin struct {
	Path     string // import path of the plugin
	New      string // ...WithConfigPath constructor of the plugin
	Register string // method passed to the factory, "" for Register
	Value    bool   // the factory takes the value itself (a sql.Plugin), not a method
	// OTel is set for a plugin that reports to the OpenTelemetry providers:
	// the client module starts them, or the plugin reports to the noop
	// provider.
	OTel bool
}

const boostFactories = "github.com/xgodev/boost/factory/contrib/"

// otelFxPath is the fx module that starts the OpenTelemetry providers.
const otelFxPath = "github.com/xgodev/boost/fx/modules/factory/contrib/go.opentelemetry.io/otel/v1"

// clientFactories are the clients inject builds, by Path + "." + Type.
var clientFactories = map[string]ClientFactory{}

func init() {
	resty := boostFactories + "go-resty/resty/v2"
	addClientFactory("github.com/go-resty/resty/v2", "Client", "resty", resty, "NewClientWithConfigPath", "boost.factory.resty", map[string]ClientPlugin{
		"log":        {Path: resty + "/plugins/local/wrapper/log", New: "NewLogWithConfigPath"},
		"health":     {Path: resty + "/plugins/local/extra/health", New: "NewHealthWithConfigPath"},
		"otel":       {Path: resty + "/plugins/contrib/dubonzi/otelresty/v1", New: "NewOtelrestyWithConfigPath", OTel: true},
		"datadog":    {Path: resty + "/plugins/contrib/datadog/dd-trace-go/v1", New: "NewDatadogWithConfigPath"},
		"prometheus": {Path: resty + "/plugins/contrib/prometheus/client_golang/v1", New: "NewPrometheusWithConfigPath"},
		"retry":      {Path: resty + "/plugins/extra/retry", New: "NewRetryWithConfigPath"},
		"requestid":  {Path: resty + "/plugins/extra/requestid", New: "NewRequestIDWithConfigPath"},
	})

	redis := boostFactories + "redis/go-redis/v9"
	redisPlugins := func(health, others string) map[string]ClientPlugin {
		return map[string]ClientPlugin{
			"health":     {Path: redis + "/plugins/local/extra/health", New: health},
			"otel":       {Path: redis + "/plugins/native/otel/v9", New: others, OTel: true},
			"datadog":    {Path: redis + "/plugins/contrib/datadog/dd-trace-go/v1", New: others},
			"prometheus": {Path: redis + "/plugins/contrib/prometheus/client_golang/v1", New: others},
		}
	}
	addClosingClientFactory("github.com/redis/go-redis/v9", "Client", "redis", redis, "NewClientWithConfigPath", "boost.factory.redis",
		redisPlugins("NewClientHealthWithConfigPath", "NewClientWithConfigPath"))
	addClosingClientFactory("github.com/redis/go-redis/v9", "ClusterClient", "redis", redis, "NewClusterClientWithConfigPath", "boost.factory.redis",
		redisPlugins("NewClusterHealthWithConfigPath", "NewClusterWithConfigPath"))

	for _, version := range []string{"v1", "v2"} {
		mongo := boostFactories + "go.mongodb.org/mongo-driver/" + version
		addClosingClientFactory(mongo, "Conn", "mongo", mongo, "NewConnWithConfigPath", "boost.factory.mongo", map[string]ClientPlugin{
			"health":     {Path: mongo + "/plugins/local/health", New: "NewHealthWithConfigPath"},
			"otel":       {Path: mongo + "/plugins/contrib/go.opentelemetry.io/contrib/v0", New: "NewOtelMongoWithConfigPath", OTel: true},
			"datadog":    {Path: mongo + "/plugins/contrib/datadog/dd-trace-go/v1", New: "NewDatadogWithConfigPath"},
			"prometheus": {Path: mongo + "/plugins/contrib/prometheus/client_golang/v1", New: "NewPrometheusWithConfigPath"},
		})
	}

	nats := boostFactories + "nats-io/nats.go/v1"
	addClosingClientFactory("github.com/nats-io/nats.go", "Conn", "nats", nats, "NewConnWithConfigPath", "boost.factory.nats", map[string]ClientPlugin{
		"health": {Path: nats + "/plugins/local/health", New: "NewHealthWithConfigPath", Register: "Plugin"},
		"log":    {Path: nats + "/plugins/local/log", New: "NewLogWithConfigPath"},
	})

	// the Google Cloud clients take the gRPC client plugins
	grpc := boostFactories + "google.golang.org/grpc/v1/client/plugins"
	grpcPlugins := func() map[string]ClientPlugin {
		return map[string]ClientPlugin{
			"log":        {Path: grpc + "/local/wrapper/log", New: "NewLogWithConfigPath"},
			"datadog":    {Path: grpc + "/contrib/datadog/dd-trace-go/v1", New: "NewDatadogWithConfigPath"},
			"prometheus": {Path: grpc + "/contrib/prometheus/client_golang/v1", New: "NewPrometheusWithConfigPath"},
		}
	}
	addClosingClientFactory("cloud.google.com/go/pubsub/v2", "Client", "pubsub", boostFactories+"cloud.google.com/pubsub/v2", "NewClientWithConfigPath", "boost.factory.gcp.pubsub", grpcPlugins())
	addClosingClientFactory("cloud.google.com/go/bigtable", "Client", "bigtable", boostFactories+"cloud.google.com/bigtable/v1", "NewClientWithConfigPath", "boost.factory.bigtable", grpcPlugins())
	addClosingClientFactory("cloud.google.com/go/bigquery", "Client", "bigquery", boostFactories+"cloud.google.com/bigquery/v1", "NewClientWithConfigPath", "boost.factory.gcp.bigquery", grpcPlugins())
	addClosingClientFactory("cloud.google.com/go/monitoring/apiv3/v2", "MetricClient", "monitoring", boostFactories+"cloud.google.com/monitoring/v1", "NewClientWithConfigPath", "boost.factory.gcp.monitoring", grpcPlugins())

	for path, factory := range map[string]string{
		"github.com/gocql/gocql":                      boostFactories + "gocql/gocql/v1",
		"github.com/apache/cassandra-gocql-driver/v2": boostFactories + "apache/cassandra-gocql-driver/v2",
	} {
		addClosingClientFactory(path, "Session", "gocql", factory, "NewSessionWithConfigPath", "boost.factory.gocql", map[string]ClientPlugin{
			"health": {Path: factory + "/plugins/local/extra/health", New: "NewHealthWithConfigPath"},
		})
	}

	// The AWS clients share the aws.Config keys of boost.factory.aws.
	aws := boostFactories + "aws/aws-sdk-go-v2/v1"
	for _, service := range []string{"sns", "sqs", "kinesis"} {
		addClientFactory("github.com/aws/aws-sdk-go-v2/service/"+service, "Client", service, aws+"/client/"+service, "NewSDKClientWithConfigPath", "boost.factory.aws", map[string]ClientPlugin{
			"datadog": {Path: aws + "/plugins/contrib/datadog/dd-trace-go.v1", New: "NewDatadogWithConfigPath"},
		})
	}

	// *sql.DB is built by the factory of the driver its @Inject names; the
	// sql plugins wrap the connector of any of them
	sqlPlugins := "github.com/xgodev/boost/factory/core/database/sql/plugins"
	db := ClientFactory{Path: "database/sql", Type: "DB", Package: "sql", Close: true,
		Drivers: map[string]ClientDriver{
			"godror": {Build: boostFactories + "godror/godror/v0.NewDBWithConfigPath", Root: "boost.factory.godror"},
			"pgx":    {Build: boostFactories + "jackc/pgx/v5.NewDBWithConfigPath", Root: "boost.factory.pgx"},
		},
		Plugins: map[string]ClientPlugin{
			"health":  {Path: sqlPlugins + "/local/health", New: "NewHealthPluginWithConfigPath", Value: true},
			"otel":    {Path: sqlPlugins + "/contrib/xsam/otelsql/v0", New: "NewOTelWithConfigPath", Value: true, OTel: true},
			"datadog": {Path: sqlPlugins + "/contrib/datadog/dd-trace-go/v1", New: "NewDatadogWithConfigPath", Value: true},
		}}
	clientFactories[db.Path+"."+db.Type] = db

	// the client of the kafka publisher driver (see publisherDrivers);
	// confluent-kafka-go binds librdkafka through cgo
	kafka := ClientFactory{Path: "github.com/confluentinc/confluent-kafka-go/v2/kafka", Type: "Producer", Package: "kafka",
		Build: boostFactories + "confluentinc/confluent-kafka-go/v2.NewProducerWithConfigPath", Root: "boost.factory.confluent", Constraint: "cgo", Close: true}
	clientFactories[kafka.Path+"."+kafka.Type] = kafka
}

func addClientFactory(path, tp, pkg, factory, build, root string, plugins map[string]ClientPlugin) {
	clientFactories[path+"."+tp] = ClientFactory{Path: path, Type: tp, Package: pkg, Build: factory + "." + build, Root: root, Plugins: plugins}
}

// addClosingClientFactory adds a client whose module closes it when the app
// stops: its Close method releases a connection the factory opened.
func addClosingClientFactory(path, tp, pkg, factory, build, root string, plugins map[string]ClientPlugin) {
	addClientFactory(path, tp, pkg, factory, build, root, plugins)
	f := clientFactories[path+"."+tp]
	f.Close = true
	clientFactories[path+"."+tp] = f
}

// driverClients returns the client types built by one of several drivers,
// sorted.
func driverClients() []string {
	var types []string
	for key, f := range clientFactories {
		if len(f.Drivers) > 0 {
			types = append(types, "*"+key)
		}
	}
	sort.Strings(types)
	return types
}

// supportedClients returns the client types inject builds, sorted.
func supportedClients() []string {
	types := make([]string, 0, len(clientFactories))
	for key := range clientFactories {
		types = append(types, "*"+key)
	}
	sort.Strings(types)
	return types
}

// PluginNames returns the names of the factory's plugins, sorted.
func (f ClientFactory) PluginNames() []string {
	names := make([]string, 0, len(f.Plugins))
	for name := range f.Plugins {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// DriverNames returns the names of the factory's drivers, sorted; none when
// one factory builds the type.
func (f ClientFactory) DriverNames() []string {
	names := make([]string, 0, len(f.Drivers))
	for name := range f.Drivers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Driver returns the factory built through its driver name.
func (f ClientFactory) Driver(name string) (ClientFactory, bool) {
	d, ok := f.Drivers[name]
	if !ok {
		return ClientFactory{}, false
	}
	f.Build, f.Root = d.Build, d.Root
	return f, true
}

// FactoryPath returns the import path of the factory.
func (f ClientFactory) FactoryPath() string {
	return f.Build[:strings.LastIndex(f.Build, ".")]
}

// Constructor returns the name of the factory's ...WithConfigPath constructor.
func (f ClientFactory) Constructor() string {
	return f.Build[strings.LastIndex(f.Build, ".")+1:]
}

// clientFactory returns the factory of the client type tp (*pkg.Type),
// written in the file of entry, when inject builds it.
func clientFactory(entry annotation.Entry, tp string) (ClientFactory, bool) {
	id, ok := pointerTo(entry, tp)
	if !ok {
		return ClientFactory{}, false
	}
	f, ok := clientFactories[id]
	return f, ok
}

// pointerTo returns "<import path>.<Type>" of the type tp (*pkg.Type),
// written in the file of entry. It is false for any other kind of type.
func pointerTo(entry annotation.Entry, tp string) (string, bool) {
	expr, err := parser.ParseExpr(tp)
	if err != nil {
		return "", false
	}
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return "", false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	path, ok := entry.Imports[pkg.Name]
	return path + "." + sel.Sel.Name, ok
}

// parsePlugins reads the plugins attribute of @Inject: "[a, b]" or a single
// name. It returns nil when raw is empty and a non-nil empty list for "[]".
func parsePlugins(raw string) ([]string, error) {
	return parseList("plugins", raw)
}

// parseClientDriver reads the drivers attribute of the @Inject of a client
// built by several factories: exactly one of them.
func parseClientDriver(f ClientFactory, raw string) (string, error) {
	names, err := parseList("drivers", raw)
	if err != nil {
		return "", err
	}
	if len(names) != 1 {
		return "", errors.NotValidf("drivers=%s: *%s.%s is built by one driver, one of %s", pluginList(names), f.Path, f.Type, strings.Join(f.DriverNames(), ", "))
	}
	if _, ok := f.Drivers[names[0]]; !ok {
		return "", errors.NotValidf("*%s.%s has no driver %s; its drivers are %s", f.Path, f.Type, names[0], strings.Join(f.DriverNames(), ", "))
	}
	return names[0], nil
}

// parseList reads the list attribute attr of an annotation: "[a, b]" or a
// single name. It returns nil when raw is empty and a non-nil empty list for
// "[]".
func parseList(attr, raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}

	open, closed := strings.HasPrefix(raw, "["), strings.HasSuffix(raw, "]")
	if open != closed {
		return nil, errors.NotValidf("%s=%s: write the list as [a, b]", attr, raw)
	}
	if open {
		raw = strings.TrimSpace(raw[1 : len(raw)-1])
	}

	names := []string{}
	if raw == "" {
		return names, nil
	}
	seen := map[string]bool{}
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		switch {
		case name == "":
			return nil, errors.NotValidf("%s=[%s] has an empty name", attr, raw)
		case seen[name]:
			return nil, errors.NotValidf("%s=[%s] lists %s twice", attr, raw, name)
		}
		seen[name] = true
		names = append(names, name)
	}
	return names, nil
}

// Client is a client inject builds through its factory: one per client type
// and name asked by @Inject parameters that no annotated function provides.
type Client struct {
	Factory   ClientFactory
	Driver    string   // driver of a factory with Drivers, "" for the others
	Name      string   // fx name of the client, "" for the default client
	Plugins   []string // in the declared order, nil when no consumer lists them
	Consumers []string // keys of the components injecting the client, sorted
}

// Clients returns the clients inject builds, sorted by type and name. A
// consumer without plugins takes the client as another consumer declares it.
// It is NotValid when plugins are listed for a client the application
// provides, a name is not reachable from an environment variable or two
// consumers of a client list different plugins. A client built by several
// factories takes the one its consumers name with drivers=; it is NotValid
// when none or two of them are named. It is AlreadyExists when two
// clients share a file (a client named "default" and the unnamed one).
func Clients(g *graph.Graph[Component]) ([]Client, error) {
	provided := providedValues(g)

	clients := map[string]*Client{}
	declaredBy := map[string]string{} // client id -> key of the consumer listing its plugins
	driverBy := map[string]string{}   // client id -> key of the consumer naming its driver
	for _, key := range g.SortedKeys() {
		comp := g.Vertices[key].Value
		for _, idx := range sortedIndexes(comp.Injects) {
			ann := comp.Injects[idx]
			tp := comp.Entry.Func.Parameters[idx].Type
			f, ok := clientFactory(comp.Entry, tp)
			if !ok || ann.Group != "" {
				continue
			}

			if provider, ok := provided[injectID(comp.Entry, tp, ann)]; ok {
				if ann.Plugins != "" {
					return nil, errors.NotValidf("@Inject on %s parameter %d has plugins, but %s is provided by %s: plugins apply only to a client inject builds",
						key, idx, tp, provider)
				}
				if ann.Drivers != "" {
					return nil, errors.NotValidf("@Inject on %s parameter %d has drivers, but %s is provided by %s: drivers apply only to a client inject builds",
						key, idx, tp, provider)
				}
				continue
			}
			if ann.Name != "" && !envSegment.MatchString(ann.Name) {
				return nil, errors.NotValidf("@Inject on %s parameter %d: client name %s must match %s so an environment variable reaches its keys",
					key, idx, ann.Name, envSegment)
			}

			plugins, err := parsePlugins(ann.Plugins)
			if err != nil {
				return nil, err
			}

			id := f.Path + "." + f.Type + "_" + ann.Name
			c, ok := clients[id]
			if !ok {
				c = &Client{Factory: f, Name: ann.Name}
				clients[id] = c
			}
			if ann.Drivers != "" {
				driver, err := parseClientDriver(f, ann.Drivers)
				if err != nil {
					return nil, errors.NewNotValid(err, fmt.Sprintf("@Inject on %s parameter %d", key, idx))
				}
				if c.Driver != "" && c.Driver != driver {
					return nil, errors.NotValidf("%s asks for the %s with driver %s, but %s asks for it with %s: the consumers of a client name the same driver, or only one names it",
						driverBy[id], c, c.Driver, key, driver)
				}
				c.Driver = driver
				driverBy[id] = key
			}
			if plugins != nil {
				if c.Plugins != nil && !slices.Equal(c.Plugins, plugins) {
					return nil, errors.NotValidf("%s asks for the %s with plugins %s, but %s asks for it with %s: the consumers of a client list the same plugins, or only one lists them",
						declaredBy[id], c, pluginList(c.Plugins), key, pluginList(plugins))
				}
				c.Plugins = plugins
				declaredBy[id] = key
			}
			if !slices.Contains(c.Consumers, key) {
				c.Consumers = append(c.Consumers, key)
			}
		}
	}

	list := make([]Client, 0, len(clients))
	for _, c := range clients {
		list = append(list, *c)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i].Factory, list[j].Factory
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		return list[i].Name < list[j].Name
	})

	for i, c := range list {
		if len(c.Factory.Drivers) == 0 {
			continue
		}
		f, ok := c.Factory.Driver(c.Driver)
		if !ok {
			return nil, errors.NotValidf("no consumer of the %s names its driver (%s): add drivers=[%s] to the @Inject of one of them; the drivers are %s",
				c, strings.Join(c.Consumers, ", "), c.Factory.DriverNames()[0], strings.Join(c.Factory.DriverNames(), ", "))
		}
		list[i].Factory = f
	}

	files := map[string]Client{}
	for _, c := range list {
		if other, dup := files[c.File()]; dup {
			return nil, errors.AlreadyExistsf("%s, asked by %s, and %s, asked by %s, would both be written to %s; rename the client",
				other, strings.Join(other.Consumers, ", "), c, strings.Join(c.Consumers, ", "), c.File())
		}
		files[c.File()] = c
	}
	return list, nil
}

// DefaultClientProvider returns the annotated function that provides the
// default client of type id ("<import path>.<Type>"), with an unnamed,
// ungrouped @Provide. inject builds that client only when none does.
func DefaultClientProvider(g *graph.Graph[Component], id string) (Component, bool) {
	return ClientProvider(g, id, "")
}

// ClientProvider returns the annotated function that provides the client of
// type id ("<import path>.<Type>") and name, with an ungrouped @Provide of
// that name; name "" is the default client. inject builds that client only
// when none does.
func ClientProvider(g *graph.Graph[Component], id, name string) (Component, bool) {
	for _, key := range g.SortedKeys() {
		comp := g.Vertices[key].Value
		for _, idx := range sortedIndexes(comp.Provides) {
			ann := comp.Provides[idx]
			if ann.Name != name || ann.Group != "" {
				continue
			}
			if got, ok := pointerTo(comp.Entry, comp.Result(idx)); ok && got == id {
				return comp, true
			}
		}
	}
	return Component{}, false
}

// ClientModule returns the import of the package inject generates for the
// default client of type id ("<import path>.<Type>") and the call of the
// module that provides it, given the import path of the output dir
// (BaseImport). It is NotValid for a type inject does not build.
func ClientModule(base, id string) (ImportData, string, error) {
	return NamedClientModule(base, id, "")
}

// NamedClientModule is ClientModule for the client named name; name "" is
// the default client.
func NamedClientModule(base, id, name string) (ImportData, string, error) {
	f, ok := clientFactories[id]
	if !ok {
		return ImportData{}, "", errors.NotValidf("inject builds no client of type *%s; it builds %s", id, strings.Join(supportedClients(), ", "))
	}
	imp, call := Client{Factory: f, Name: name}.Module(base)
	return imp, call, nil
}

// providedValues maps the id of each value an annotated function provides
// to the key of its first provider.
func providedValues(g *graph.Graph[Component]) map[string]string {
	provided := map[string]string{}
	for _, key := range g.SortedKeys() {
		comp := g.Vertices[key].Value
		for _, idx := range sortedIndexes(comp.Provides) {
			id := xid(comp.Entry, comp.Result(idx), comp.Provides[idx])
			if _, ok := provided[id]; !ok {
				provided[id] = key
			}
		}
	}
	return provided
}

func pluginList(plugins []string) string {
	return "[" + strings.Join(plugins, ", ") + "]"
}

func (c Client) nameOrDefault() string {
	if c.Name == "" {
		return "default"
	}
	return c.Name
}

// String describes the client in messages: "quote client (*github.com/go-resty/resty/v2.Client)".
func (c Client) String() string {
	return c.nameOrDefault() + " client (*" + c.Factory.Path + "." + c.Factory.Type + ")"
}

// Root returns the config root of the client: the factory's root for the
// default client, <factory root>.clients.<name> for a named one.
func (c Client) Root() string {
	if c.Name == "" {
		return c.Factory.Root
	}
	return c.Factory.Root + ".clients." + c.Name
}

// PluginRoot returns the config root of a plugin of the client.
func (c Client) PluginRoot(plugin string) string {
	return c.Root() + ".plugins." + plugin
}

// Ident is the exported identifier of the client in generated code: its
// name plus its type ("QuoteClient", "DefaultClusterClient").
func (c Client) Ident() string {
	return upperFirst(c.nameOrDefault()) + c.Factory.Type
}

// File returns the path, relative to OutputDir, of the client's file.
func (c Client) File() string {
	return path.Join("client", c.Factory.Path, strings.ToLower(c.nameOrDefault())+"_"+strings.ToLower(c.Factory.Type)+".go")
}

// Import returns the import of the generated package holding the client,
// given the import path of the output dir (BaseImport).
func (c Client) Import(base string) ImportData {
	p := path.Join(base, "client", c.Factory.Path)
	return ImportData{Alias: Alias("client", c.Factory.Package, p), Path: p}
}

// Module returns the import of the client's package and the call of the
// module that provides the client.
func (c Client) Module(base string) (ImportData, string) {
	imp := c.Import(base)
	return imp, imp.Alias + "." + c.Ident() + "Module()"
}

// clientData collects what the client template needs for one client.
func clientData(c Client) ClientData {
	ident := c.Ident()
	data := ClientData{
		Package:    packageIdent(c.Factory.Package),
		Ident:      ident,
		Var:        strings.ToLower(ident[:1]) + ident[1:],
		Desc:       c.String(),
		Root:       c.Root(),
		Env:        ConfigEnv(c.Root(), "*"),
		Module:     c.Factory.Path + "." + ident,
		Target:     "new" + ident,
		Type:       "*factory." + c.Factory.Type,
		Build:      c.Factory.Constructor(),
		Constraint: c.Factory.Constraint,
		Names:      strings.Join(c.Plugins, ", "),
		Close:      c.Factory.Close,
		Imports: []ImportData{
			{Alias: "factory", Path: c.Factory.FactoryPath()},
			{Alias: "contextfx", Path: "github.com/xgodev/boost/fx/modules/core/context"},
		},
	}
	if c.Factory.Path != c.Factory.FactoryPath() {
		data.Type = "*client." + c.Factory.Type
		data.Imports = append(data.Imports, ImportData{Alias: "client", Path: c.Factory.Path})
	}
	if c.Name != "" {
		data.Target = "fx.Annotate(" + data.Target + ", fx.ResultTags(" + goString(fmt.Sprintf("name:%q", c.Name)) + "))"
	}
	for _, name := range c.Plugins {
		plugin := c.Factory.Plugins[name]
		alias := name + "plugin"
		register := plugin.Register
		if register == "" && !plugin.Value {
			register = "Register"
		}
		data.Plugins = append(data.Plugins, ClientPluginData{Name: name, Alias: alias, New: plugin.New, Register: register})
		data.Imports = append(data.Imports, ImportData{Alias: alias, Path: plugin.Path})
		data.OTel = data.OTel || plugin.OTel
	}
	if data.OTel {
		data.Imports = append(data.Imports, ImportData{Alias: "otelfx", Path: otelFxPath})
	}
	return data
}

// clientsByConsumer maps the key of each consumer to the clients it injects.
func clientsByConsumer(clients []Client) map[string][]Client {
	byConsumer := map[string][]Client{}
	for _, c := range clients {
		for _, key := range c.Consumers {
			byConsumer[key] = append(byConsumer[key], c)
		}
	}
	return byConsumer
}
