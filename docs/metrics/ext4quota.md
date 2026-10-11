# ext4 quota

Reported for whole-filesystem ext4 mounts with user quota accounting on, read
via `quotactl(Q_GETNEXTQUOTA)`. Covers classic mount options (`usrquota` / `quota` / `usrjquota=...`)
and feature-based / hidden quotas (`tune2fs -O quota` + `quotaon`) that omit
those options from `/proc/self/mountinfo`.

| Metric | Type | Description |
| --- | --- | --- |
| `ext4_quota_user_used_bytes{mountpoint,uid,user}` | gauge | Space used, in bytes. |
| `ext4_quota_user_soft_limit_bytes{mountpoint,uid,user}` | gauge | Soft space limit, in bytes (0 means unlimited). |
| `ext4_quota_user_hard_limit_bytes{mountpoint,uid,user}` | gauge | Hard space limit, in bytes (0 means unlimited). |
| `ext4_quota_user_used_inodes{mountpoint,uid,user}` | gauge | Inodes used. |
| `ext4_quota_user_soft_limit_inodes{mountpoint,uid,user}` | gauge | Soft inode limit (0 means unlimited). |
| `ext4_quota_user_hard_limit_inodes{mountpoint,uid,user}` | gauge | Hard inode limit (0 means unlimited). |
