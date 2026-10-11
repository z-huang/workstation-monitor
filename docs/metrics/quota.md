# Quota

Per-user disk quotas, read via `quotactl(Q_GETNEXTQUOTA)`. Users with no
usage and no limits are omitted.

- **ext4**: every whole-filesystem ext4 mount with user quota accounting on.
  Covers classic mount options (`usrquota` / `quota` / `usrjquota=...`) and
  feature-based / hidden quotas (`tune2fs -O quota` + `quotaon`) that omit
  those options from `/proc/self/mountinfo`.
- **xfs**: XFS mounts with user quota accounting enabled
  (`usrquota` / `uquota` / `uqnoenforce` in mountinfo).

| Metric | Type | Description |
| --- | --- | --- |
| `quota_user_used_bytes{fstype,mountpoint,uid,user}` | gauge | Space used, in bytes. |
| `quota_user_soft_limit_bytes{fstype,mountpoint,uid,user}` | gauge | Soft space limit, in bytes (0 means unlimited). |
| `quota_user_hard_limit_bytes{fstype,mountpoint,uid,user}` | gauge | Hard space limit, in bytes (0 means unlimited). |
| `quota_user_used_inodes{fstype,mountpoint,uid,user}` | gauge | Inodes used. |
| `quota_user_soft_limit_inodes{fstype,mountpoint,uid,user}` | gauge | Soft inode limit (0 means unlimited). |
| `quota_user_hard_limit_inodes{fstype,mountpoint,uid,user}` | gauge | Hard inode limit (0 means unlimited). |

`user` is empty when the uid has no local account.
