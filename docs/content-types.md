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

A JSON media type which no pattern matches is named after itself: `application/vnd.example+json` gives `FindPetsApplicationVndExamplePlusJSONRequestBody`. To give it a shorter name, list it under a short name of your own:

```yaml
output-options:
  content-types:
    V1: ['^application/vnd\.mycompany\.v1\+json$']
```

This gives `FindPetsV1RequestBody`.

Two media types under one short name get the same type names. When both are JSON and one request body or one response uses both, the generator stops with an error which names them. Give each a short name of its own, with the `+json` marker described below for one which is not JSON by its name.

## Which media types are JSON

A JSON media type is typed by its schema, and encoded and decoded as JSON by generated clients and servers. Any other is passed along as it is: a body as an `io.Reader`, a parameter as a `string`.

A media type is JSON if either holds:

- It is `application/json`, or has the `+json` suffix, such as `application/vnd.example+json` and `application/problem+json`. This does not depend on the mapping: such a media type is JSON under any short name, or none.
- It matches a pattern under a key which ends in `+json`.

So a media type which is JSON without looking like it is declared with the `+json` marker on its key:

```yaml
output-options:
  content-types:
    AmzJSON+json: ['^application/x-amz-json-1\.1$']
```

The marker says that the media types under the key are JSON. It is not part of the short name, which is `AmzJSON` here: the request body type of a `PutItem` operation is `PutItemAmzJSONRequestBody`. A short name is written with the marker or without it, not both.

A key without the marker only names types, whatever its short name. A media type listed under `JSON` is named with `JSON` and is still passed along as it is.

### Next to `application/json`

With a short name of its own, as above, the media type can be used next to `application/json`, or next to any other JSON media type, on one request body or one response. Each has its own type, its own client method and its own response field.

### Sharing the `JSON` name

To have the types of the media type named with `JSON`, like those of `application/json`, put the marker on that key:

```yaml
output-options:
  content-types:
    JSON+json: ['^application/json$', '^application/x-amz-json-1\.1$']
```

Keep `^application/json$` in the list, since this entry replaces the default one for `JSON`.

Sharing the name has a limit: the media type cannot be used next to `application/json` on one request body or response, and the generator stops with an error when it finds the two together. Give it a short name of its own when it has to.

### Responses in such a media type

A generated client decodes a response in a media type declared with the marker when the `Content-Type` of the response names that media type, with any parameters and in any case.

Not every such media type needs declaring. `text/json` is not JSON by default, and specifications written by ASP.NET tooling list it next to `application/json` on every response. Such a specification works as it is: the generated client decodes into the `application/json` field any response whose `Content-Type` contains `json`.

## Servers which do not decode a media type

A strict server takes a typed request body for every JSON media type. Decoding the request is left to the router's own binder where the router has one, and Echo and Fiber have binders which go by the `Content-Type` of the request. They know `application/json`, and Fiber knows the `+json` suffix. Neither knows a media type which is JSON because the mapping says so, so they refuse such a request, and the response says that the binder does not decode that `Content-Type`.

Echo and Fiber v3 can be given a binder for the media type: see the [Echo](echo-server.md#json-request-bodies-in-other-media-types), [Echo v5](echo5-server.md#json-request-bodies-in-other-media-types) and [Fiber v3](fiber-v3-server.md#json-request-bodies-in-other-media-types) pages. [Fiber v2](fiber-server.md#json-request-bodies-in-other-media-types) cannot. The other servers decode the body whatever its `Content-Type` says. The [README](../README.md#servers-clients-and-media-types) has the table.

## Media types which are not JSON

Listing any other media type under a short name, such as `CSV: ['^text/csv$']`, generates models and named request bodies for it. It is still passed along as it is: servers receive and return an `io.Reader`, and client responses expose only the raw body. A strict server can also return a function that writes the body: see [Streamed responses and errors in a strict server](strict-server-responses.md).

Renaming a built-in short name keeps how its media type is handled. To rename `Formdata` to `Form`, add the new name and empty the old one:

```yaml
output-options:
  content-types:
    Form: ['^application/x-www-form-urlencoded$']
    Formdata: []
```
