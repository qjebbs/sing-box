### Structure

A string or an object.

When string, the tag of a shared health check defined in the top-level [`health_checks`](/configuration/#health_checks) option.

When object:

```json
{
  "interval": "5m",
  "url": "https://www.gstatic.com/generate_204",
  "idle_timeout": "30m",
  "relay_path": [
    "proxy-a",
    "proxy-b"
  ]
}
```

Health checks are used to check and provide health status information of nodes for outbound groups.
They can be shared by multiple outbound groups to avoid redundant health check overhead.

The connections the groups carry are watched as well, so a node that passes its checks
and then drops the traffic is not trusted until its next scheduled check: after a few
failed connections within a short window the node is checked again. The check replaces
its latest result instead of adding one, so the results of every node stay as evenly
sampled as the interval made them.

That check is also the one that decides whether the node is used right now. A failed
connection can be the client, the destination or the network, which is why a few of them
are needed; a failed scheduled check on its own does not mark the node failed or suspend
it, but it still temporarily demotes the node by its near-term failure weight. A node
whose own connections were already failing, and whose check then failed too, is suspended:
it is not selected for new connections until a check passes. A suspended node ranks with
the nodes that are alive but not qualified, so it is still used when nothing better is
left. The health report marks it with `suspended`.

Each entry of the top-level `health_checks` uses the same object structure, with an additional `tag` field:

```json
{
  "health_checks": [
    {
      "tag": "default",
      "interval": "5m",
      "url": "https://www.gstatic.com/generate_204"
    }
  ]
}
```

!!! warning ""

    A health check must be configured explicitly on each outbound group. There is no implicit default health check.

### Fields

#### interval

The interval of health check for each node. Must be greater than `10s`, default is `5m`, and `2m` is recommended.

The window and the number of checks the delay statistics read follow from it.

```
checks = max(8, ceil(20 minutes / interval))
```

That is, the window is never shorter than 20 minutes and never holds fewer than 8 checks. For example:

| `interval` | Checks | Span |
| --- | --- | --- |
| `1m` | 20 | 20 minutes |
| `2m` | 10 | 20 minutes |
| `5m` | 8 | 40 minutes |
| `10m` | 8 | 80 minutes |

The window is not left to the user: it is held between "enough samples" and "close to now" at
once, and a value outside them does not fail, it only ranks the nodes worse.

#### url

The URL for health check. Default is `https://www.gstatic.com/generate_204`.

#### idle_timeout

The duration after which checks are paused when all outbound groups using this
health check are inactive. Checks resume as soon as a group is used again. `0`
keeps checking continuously, values smaller than `interval` are raised to
`interval`.

If this health check is used by any outbound group with an `idle` objective, idle probes continue
while regular checks are paused. At most one check is made per 30-minute slot,
providing a reliable baseline for evaluating node load.

#### relay_path

Run the health check as a relay, with the checked node as the entry.

Restrictions: The nodes other than the entry cannot be outbound groups, so `selector`, `loadbalance`,
etc. are not supported here.

Let's say the Entry is an outbound group, and you configure a relay as follows:

```json
{
  "tag": "relay",
  "type": "relay",
  "outbounds": ["Entry Group", "Hop", "Exit"]
}
```

The actual chain is: `a node of Entry Group` -> `Hop` -> `Exit`

And you want the health check chain to be the same as above, just configure the nodes other than
the entry:

```json
"relay_path": ["Hop", "Exit"]
```

The check chain will be: `the checked node of Entry Group` -> `Hop` -> `Exit`

If not, it would be almost impossible to detect such nodes, which are fine to use directly, but not when they're used as an upstream, due to audit rules and other reasons.
Configuring this item can also avoid the server from hijacking the test request, and improve the accuracy of the health check.
