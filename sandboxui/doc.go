// Package sandboxui serves product screens for Fabricate scenarios.
//
// Every screen is a static app built from apps/sandbox-ui with the
// @fabricate/sandbox-ui runtime. The console hosts them at
// /apps/<resource>/<scenario>/. The page loads the scenario document and
// renders that state. A running sandbox adds ?sandbox=&service= so the same
// build reads the service's current state. Resource apps share this host,
// this URL shape, and this library.
package sandboxui
