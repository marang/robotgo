---
type: C4 System
title: "Entire-Dagu"
description: "Admits configured repository events and reports verified source-specific results."
status: stable
groma:
  id: integration
---

Admits configured repository events and reports verified source-specific results.

## Relationships

| Source | Target | Description | Technology |
| --- | --- | --- | --- |
| [Entire-Dagu](integration.md) | [Dagu CI on OVH](ci.md) | Request the fixed workflow for the exact commit | Dagu API |
| [Entire-Dagu](integration.md) | [Entire](entire.md) | Publish the verified branch check | Entire checks |
