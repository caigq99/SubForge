# SubForge

SubForge is a Go rewrite of Sub-Store focused on fast subscription processing,
normalized node management, and compatible Clash (Mihomo) and V2rayN outputs.

The project targets one node pool with two client outputs. The processing
pipeline is designed around fetch, parse, normalize, operate, render, and
snapshot stages so both outputs can be generated consistently.

Development discipline and architecture decisions are documented in
[`DESIGN.md`](DESIGN.md) and [`TASKS.md`](TASKS.md).

## Build and run

```sh
make build
make test
make run
```

The server listens on `:8080` by default. Set `PORT` to use another port. Use
`./bin/subforge -version` to print the current version.

## License

SubForge is released under the GNU Affero General Public License, version 3.0
(AGPL-3.0). See [`LICENSE`](LICENSE) for the full license text and
[`NOTICE.md`](NOTICE.md) for project provenance and third-party dependency
notice maintenance.
