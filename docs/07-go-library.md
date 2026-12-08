# Use it as a Go library

The program is built from packages you can import into your own tools. They live in the same module,
`github.com/brandonatecho/echo-requests`.

| Package | What it is |
|---|---|
| `echoreq` | Client for the Echo platform API: access key to token, catalog and per-version lookups, and listing, filing and following artifact requests. |
| `manifest` | Parsers for the [supported files](03-supported-files.md), returning the dependencies and their versions. |
| `resolve` | The latest version of a package from its ecosystem's public registry. |
| `check` | The answer for each dependency, and the request for the missing ones. |
| `cover` | Package-level coverage of an SBOM, and the request logic built on it. |
| `update` | Lets a program that ships as GitHub release archives update itself: find the latest release, remember a skipped version, install it in place. |
| `web` | The web page's server and API. |

## Check some files and plan a request

```go
c := echoreq.New(keyName, key)

var results []*manifest.Result
for name, data := range files { // file name -> bytes
	r, err := manifest.Read(name, data)
	if err != nil {
		return err
	}
	results = append(results, r)
}

rep := (&check.Checker{Echo: c, Latest: resolve.New().Latest}).Check(ctx, results)
for _, e := range rep.Entries {
	fmt.Println(e.Source, e.Name, e.Checked, e.Status) // missing, available, patched, ...
}

filing, err := check.Request(ctx, c, rep, false) // false: plan only, nothing is filed
fmt.Println(filing.ToFile)                       // pass true to file them
```

`check.Request` leaves out anything already requested and never requests versions that are under review, blocked or
unknown. `echoreq.Client` is safe for concurrent use and refreshes its token when it expires.

## Keeping up with the Echo API

`echoreq` is checked against Echo's published OpenAPI spec (`https://api.echohq.com/swagger/v2-json`). A trimmed copy is
kept in `echoreq/testdata/`, and a contract test fails when the API no longer matches what the client sends and decodes.
See [CONTRIBUTING.md](https://github.com/brandonatecho/echo-requests/blob/main/CONTRIBUTING.md#keeping-the-client-in-step-with-echos-api).
