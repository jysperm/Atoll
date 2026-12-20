# Atoll Discovery Protocol

This document specifies how Atoll instances keep an index of public items together, and find items in it by what they are about.

This is version **2** of the protocol.

It is optional, and independent of the Atoll protocol in `PROTOCOL.md`, from which it takes only the idea of an instance, known by its domain, and the form and addresses of items. It uses no signatures. An instance that does not take part answers `404` under `/discovery/`.

## Overview

The index is a distributed hash table. A model turns texts into vectors, so that texts about similar things have vectors close to each other, and the space of vectors is divided into cells. Each cell is kept by a few instances, chosen by their domains. An instance tells the keepers of a cell that it has items there; they read and embed the items themselves. A search asks the keepers of the cells closest to what is searched for.

## Networks

A network is what instances have to agree on to find each other's items. Networks come and go with releases of Atoll and are defined in its code, in `internal/discovery/networks.go`, which has the last word. The one at present is described here:

- The model. This is `multilingual-e5-small-neutral`: the vector is the normalized mean of the last layer of `multilingual-e5-small` over all tokens, of 384 dimensions, without its components along the directions in `internal/embed/e5.languages`, and normalized again. The model otherwise puts texts of one language close together, whatever they are about. The file holds orthogonal unit vectors one after another, as little-endian 32-bit floats.
- The cells: the unit vector at the centre of each, with every component multiplied by 127 and rounded to a signed byte, one after another. There are 256, in `internal/discovery/networks`.
- How many cells an item goes into: 3.

A network's id is the first 16 hexadecimal digits of the SHA-256 of the model's name, the number of cells an item goes into (four bytes, little-endian) and the cells; here it is `2c896d11b23cb7be`. The cells are trained anew from time to time, which makes a new network. An instance can be in several networks at once, and should stay in an old one until few are left there.

Vectors are exchanged as unit vectors with every component multiplied by 127 and rounded to a signed byte, in base64. The closest cells are those whose centres have the largest dot product with the vector.

The text an item is embedded from is its `title`, its `content_text`, and the `title` of each entry in `attachments`, each trimmed, those that are empty left out, joined with line feeds, and cut to the first 1000 Unicode code points. As the model requires, `passage: ` is put before it, and `query: ` before what is searched for. Items that are public and not a reaction, a follow or another action are in the index, if this text is not empty.

## Finding Instances

Domains and cells have keys in one space: the SHA-256 of `node:` and the domain, and of `cell:` and the cell's number as four bytes, big-endian. How far apart two keys are is their XOR, read as a number. The keepers of a cell in a network are the 5 instances in that network closest to it, on different registrable domains as far as there are enough.

`GET /discovery/nodes.json?near={key}`, with the key in hexadecimal, returns the version of this protocol the instance speaks, the software implementation (`powered_by`, as in `PROTOCOL.md`), the networks it is in, and up to 40 others it knows, the closest to the key first:

```json
{
  "discovery": 2,
  "powered_by": "Atoll (jysperm/Atoll)",
  "networks": ["2c896d11b23cb7be"],
  "nodes": [{ "domain": "bob.example", "networks": ["2c896d11b23cb7be"] }]
}
```

To find the keepers of a cell, an instance asks the closest instances it knows for closer ones, until there are none. What one instance says about another is only a hint: an instance is taken to be in a network when it says so itself.

## Announcing Items

`GET /discovery/posts.json?network={id}&cells={numbers}&after={id}` lists an instance's own items in some cells of a network, the numbers separated by commas. If there is a next page, `after` is in the answer.

```json
{
  "posts": [{ "id": "k3v9x0mq7d2a", "modified": "2026-12-12T09:41:00Z", "cells": [17, 203] }],
  "after": "k3v9x0mq7d2a"
}
```

An instance tells the keepers of a cell to read this list when an item enters the cell, changes or leaves it, and otherwise every 3 days:

```
POST /discovery/announce
{ "domain": "alice.example", "cells": { "2c896d11b23cb7be": [17, 203] } }
```

The answer is `202`. The keeper reads the list from that domain, so it does not matter who sent the announcement.

- It fetches new and changed items from the same domain, without a signature, and computes their vectors. An item is kept only in cells that are in fact among the closest to it, with some tolerance, because vectors differ slightly between processors.
- It drops items that are no longer in the list, and those that have not been renewed for 7 days.
- It may limit how much it takes from one registrable domain. Atoll takes 500 new items a day.

## Searching

```
POST /discovery/search
{ "networks": ["2c896d11b23cb7be"], "vector": "…", "since": "2026-12-10T00:00:00Z", "limit": 50 }
```

`since` and `limit` are optional; `since` leaves out items that entered the index earlier. The answer has the closest of all items the instance keeps, whatever their cell, and of its own:

```json
{ "results": [{ "domain": "bob.example", "id": "9qz4jy6bs0fp", "score": 0.87 }] }
```

Atoll asks up to 16 instances, keepers of the closest cells first, and up to twice as many if that finds too little. `score` is the cosine of the two vectors, but only the word of the instance asked. The searcher fetches the items from their authors, also without a signature, before it shows them, and computes the score itself.

The instances a search asks learn what is searched for, roughly, and from which address.

## User-Agent

Requests to `/discovery/` endpoints carry the implementation's name (as in `PROTOCOL.md`) and `discovery/{version}` in `User-Agent`:

```
User-Agent: Atoll (jysperm/Atoll) discovery/2
```

## Versions

- The version is a whole number, separate from that of the Atoll protocol. It goes up with every change that noticeably affects older implementations or requires telling versions apart: changes to the messages, the vector format, how keepers are chosen, or adding or changing networks.
- As in the Atoll protocol, unknown members are ignored, and incompatibility is for the newer side to deal with.
- Interoperability across versions still rests on sharing a network id in `networks`, not on having the same version number, so instances can overlap while migrating to a new network.
