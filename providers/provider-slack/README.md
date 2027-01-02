# provider-slack

A native [Crossplane provider][providers] for Slack. It manages Slack channels
(`Channel`) and the users in them (`ChannelMember`) as namespaced managed
resources in the `slack.m.rezakara.demo/v1alpha1` API group.

See [DESIGN.md](DESIGN.md) for how it works. [hack/verify-slack.sh](hack/verify-slack.sh)
checks the Slack API behaviour the design relies on.

## Resources

| Kind | Scope | Purpose |
| --- | --- | --- |
| `Channel` | namespaced | One Slack channel |
| `ChannelMember` | namespaced | One user in one channel |
| `ProviderConfig` | namespaced | Slack credentials from Secrets in its own namespace |
| `ClusterProviderConfig` | cluster | Slack credentials shared by all namespaces |
| `ProviderConfigUsage` | namespaced | Blocks deleting a config that is in use |

Examples are in [examples/](examples).

## Developing

```shell
# Generate deepcopy, managed resource methods and CRDs (package/crds)
$ make generate

# Lint and test
$ make lint test

# Build the provider binary, runtime image and Crossplane package
$ make build
$ make xpkg

# Run out-of-cluster against the current kubeconfig
$ kubectl apply -f package/crds
$ make run
```

[providers]: https://docs.crossplane.io/latest/packages/providers/
