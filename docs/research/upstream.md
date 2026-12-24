# Working with kubeport

Status on 2026-12-24: **nobody has contacted the kubeport maintainer yet.** This has to be done by a person, before the first release if possible.

## Questions to settle

1. Is the live `profile init` from the 0.2 plan still intended, and is someone working on it?
2. Would a profile that records coverage and sources be useful there?
3. Would importing a KubeTraverse profile, or exporting one as a kubeport profile, help anyone?

## What could be exchanged

| kubeport profile field | KubeTraverse evidence |
|---|---|
| `storage.classes`, `storage.default_class` | `storageClasses` |
| `storage.rwx_classes` | A `storageClass` declaration with access modes |
| `ingress.default_class` | The default entry in `ingressClasses` |
| `api_groups` | `apiResources` |
| `psa_level` | `namespacePolicies`, for one namespace |
| `load_balancer` | A `loadBalancer` declaration |

A kubeport profile has no place for coverage, sources and dates. An export would lose them, so it may only contain sections that were read completely. No converter exists yet, because nobody has asked for one.

## Draft message

This draft was not sent. Whoever sends it should rewrite it in their own words.

> Hi, I have been working on a small tool that records what a cluster offers (classes, APIs, Pod Security level) with a read-only role, and checks manifests against that record. While comparing it with kubeport I saw that your 0.2 plan has a live `profile init`. I don't want to build the same thing twice. Are you still planning it? If so, I could contribute the collector, including how it handles lists it is not allowed to read. If not, would an export to your profile format be useful to you?

## Outcome

Record the answer here, with a link if it is public.
