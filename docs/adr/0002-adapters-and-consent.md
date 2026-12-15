# 0002 · Local adapters and worker consent

Accepted for Prototype 1 on 2026-12-14.

Personal machines need a predictable execution surface. A worker pulls one fixed operation at a time after explicit process-level opt-in. Only dataset.lines.v1 is compiled into the agent. The controller plans a bounded list of object keys. The worker validates the adapter and key again and streams input from a configured S3 endpoint. No remote executable, shell, filesystem path or runtime plugin is accepted.

An adapter plans partitions and executes a partition against a read-only source interface. Runtime composition supplies the implementation. This first result type carries a scalar. Extend versioned contracts deliberately for richer results. A finished partition is the smallest checkpoint. A lost attempt starts its partition from byte zero.

One Go execution slot and a soft memory target keep the baseline portable. They cannot enforce a hard host quota. The initial deployment assumes trusted peers and immutable inputs. Hard quotas, identity, immutable versions and per-worker credentials are prerequisites for broader use.
