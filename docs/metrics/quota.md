# Quota

Per-user disk quotas on local ext4 and XFS filesystems: how much space and
how many inodes each user has used, and their limits. Use these to see who is
close to their quota. The data is read from the kernel with
`quotactl(Q_GETNEXTQUOTA)`, so the `quota` tools don't need to be installed.
The exporter must run as root.

Every metric on this page has these labels:

| Label | Value |
| --- | --- |
| `fstype` | `ext4` or `xfs`. |
| `mountpoint` | Where the filesystem is mounted. |
| `uid` | User ID that owns the quota entry. |
| `user` | User name for `uid`, or empty if it can't be resolved. |

Which filesystems are included:

- **ext4**: every ext4 mount is tried. This covers quotas turned on with mount
  options (`usrquota`, `quota`, `usrjquota=...`) and quotas turned on with
  `tune2fs -O quota` and `quotaon`, which don't show up in the mount options.
  Mounts where user quota is off are skipped.
- **XFS**: mounts with user quota accounting on (`usrquota`, `uquota` or
  `uqnoenforce` in the mount options).

## Common queries

```promql
# Users over their soft space limit
quota_user_used_bytes > quota_user_soft_limit_bytes and quota_user_soft_limit_bytes > 0

# Users above 90% of their hard space limit
quota_user_used_bytes / (quota_user_hard_limit_bytes > 0) > 0.9

# Users over their soft inode limit
quota_user_used_inodes > quota_user_soft_limit_inodes and quota_user_soft_limit_inodes > 0

# Top 10 users by space on each filesystem
topk by (mountpoint) (10, quota_user_used_bytes)

# Total space each user uses across all quota filesystems
sum by (user) (quota_user_used_bytes)
```

## Caveats

- **A limit of 0 means unlimited.** Exclude zero limits before comparing, as
  the queries above do.
- **Users with no usage and no limits are left out,** like `repquota` without
  `-v`. A user whose usage drops to 0 and who has no limit disappears.
- **Only user quotas are exported.** Group and project quotas, and grace
  times, are not.
- **Each filesystem is reported once.** Bind mounts of part of a filesystem
  are ignored. If the same filesystem is mounted in several places, for
  example `/data1` and an autofs mount of it under `/nfs/<host>/data1`, the
  mount that is not under autofs is used.

## Metrics

### quota_user_used_bytes

Gauge. Space the user is using, in bytes.

### quota_user_soft_limit_bytes

Gauge. Soft space limit in bytes. 0 means unlimited.

### quota_user_hard_limit_bytes

Gauge. Hard space limit in bytes. 0 means unlimited.

### quota_user_used_inodes

Gauge. Number of inodes (files and directories) the user owns.

### quota_user_soft_limit_inodes

Gauge. Soft inode limit. 0 means unlimited.

### quota_user_hard_limit_inodes

Gauge. Hard inode limit. 0 means unlimited.
