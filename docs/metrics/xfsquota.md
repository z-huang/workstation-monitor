# XFS quota

Reported for XFS mounts with user quota accounting enabled
(`uquota` / `uqnoenforce` / `quota` / `qnoenforce`).

| Metric | Type | Description |
| --- | --- | --- |
| `xfs_quota_user_used_bytes{mountpoint,uid,user}` | gauge | Space used, in bytes. |
| `xfs_quota_user_soft_limit_bytes{mountpoint,uid,user}` | gauge | Soft space limit, in bytes (0 means unlimited). |
| `xfs_quota_user_hard_limit_bytes{mountpoint,uid,user}` | gauge | Hard space limit, in bytes (0 means unlimited). |
| `xfs_quota_user_used_inodes{mountpoint,uid,user}` | gauge | Inodes used. |
| `xfs_quota_user_soft_limit_inodes{mountpoint,uid,user}` | gauge | Soft inode limit (0 means unlimited). |
| `xfs_quota_user_hard_limit_inodes{mountpoint,uid,user}` | gauge | Hard inode limit (0 means unlimited). |
