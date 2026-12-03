# Rate-limit bucket expiry

This branch carries a narrow fix on Traefik v3.8.0 for
[premature bucket expiry](https://github.com/traefik/traefik/issues/13957),
following the approach in [upstream PR 13958](https://github.com/traefik/traefik/pull/13958).

A bucket remains until its entire burst and any accepted reservation can refill.
An extra second covers the in-memory expiry map's whole-second timestamps. Both
the native in-memory and Redis implementations use this TTL. Request allowance,
refill rate, reservation delay and error handling are unchanged.

For example, a depleted 1 request/second, burst-60 bucket stays for 62 seconds
after its last request. Three idle seconds earn approximately three requests;
they no longer recreate a full 60-request bucket.

The patch does not add fail-open behavior or repair the separate in-memory
bucket-creation race. Redis-backed enforcement uses the existing atomic Lua
script. Losing the store can still produce HTTP 500 responses.

Run the package tests with:

```console
go test ./pkg/middlewares/ratelimiter/...
```

`Dockerfile.source` builds the unchanged dashboard and patched binary from this
source using the release's Go 1.27.4 toolchain. It runs the rate-limit package
tests before producing the image. The ordinary upstream runtime Dockerfile is
unchanged. Release tags and image tags must be immutable.
