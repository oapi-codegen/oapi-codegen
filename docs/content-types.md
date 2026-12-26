# Media types: what is JSON, and what the types are called

`output-options.content-types` maps a short name to a list of regular expressions, which are matched against the media types of request bodies, responses and parameters with `content`. These are the defaults:

```yaml
output-options:
  content-types:
    JSON:      ['^application/json$']
    Formdata:  ['^application/x-www-form-urlencoded$']
    Multipart: ['^multipart/']
    Text:      ['^text/plain$']
```

An entry in your configuration replaces the default entry of the same name; the pattern lists are not merged. An empty list disables a short name. A media type which matches patterns under two short names is an error when the code is generated.

The mapping is yours to curate. The defaults cover the common cases, and the rules below are all there is: nothing is inferred beyond them.

## Short names name the types

The short name is used in the names of generated types and methods, such as the `JSON` in `FindPetsJSONRequestBody`.

A JSON media type which no pattern matches is named after itself: `application/vnd.api+json` gives `FindPetsApplicationVndAPIPlusJSONRequestBody`. To give it a shorter name, list it under a short name of your own:

```yaml
output-options:
  content-types:
    V1: ['^application/vnd\.mycompany\.v1\+json$']
```

This gives `FindPetsV1RequestBody`.

Two media types under one short name get the same type names, which does not compile when both are used by one request body or one response. Give each a short name of its own.

## Which media types are JSON

A JSON media type is typed by its schema, and encoded and decoded as JSON by generated clients and servers. Any other is passed along as it is: a body as an `io.Reader`, a parameter as a `string`.

A media type is JSON if either holds:

- It is `application/json`, or has the `+json` suffix, such as `application/vnd.api+json` and `application/problem+json`. This does not depend on the mapping: such a media type is JSON under any short name, or none.
- It matches a pattern under the `JSON` short name.

So a media type which is JSON without looking like it is declared by listing it under `JSON`:

```yaml
output-options:
  content-types:
    JSON: ['^application/json$', '^application/x-amz-json-1\.1$']
```

Keep `^application/json$` in the list, since yours replaces the default one. The types of the media type are named with `JSON`, like those of `application/json`.

That makes for one limit. A media type which is JSON only by being listed under `JSON` cannot be used next to `application/json` on one request body or response: both are named `JSON`, and it cannot be listed under a second short name as well.

`text/json` is an example. It is not JSON by default, and specifications written by ASP.NET tooling list it next to `application/json` on every response. Such a specification works as it is: the generated client decodes any response whose `Content-Type` contains `json`.

## Media types which are not JSON

Listing any other media type under a short name, such as `CSV: ['^text/csv$']`, generates models and named request bodies for it. It is still passed along as it is: servers receive and return an `io.Reader`, and client responses expose only the raw body.

Renaming a built-in short name keeps how its media type is handled. To rename `Formdata` to `Form`, add the new name and empty the old one:

```yaml
output-options:
  content-types:
    Form: ['^application/x-www-form-urlencoded$']
    Formdata: []
```
