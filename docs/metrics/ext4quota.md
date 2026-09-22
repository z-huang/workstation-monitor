# ext4 quota

Reported for ext4 mounts with user quota accounting enabled
(`usrquota` / `quota` / `usrjquota=...`).

| Metric | Type | Description |
| --- | --- | --- |
| `ext4_quota_user_used_bytes{mountpoint,uid,user}` | gauge | Space used, in bytes. |
| `ext4_quota_user_soft_limit_bytes{mountpoint,uid,user}` | gauge | Soft space limit, in bytes (0 means unlimited). |
| `ext4_quota_user_hard_limit_bytes{mountpoint,uid,user}` | gauge | Hard space limit, in bytes (0 means unlimited). |
| `ext4_quota_user_used_inodes{mountpoint,uid,user}` | gauge | Inodes used. |
| `ext4_quota_user_soft_limit_inodes{mountpoint,uid,user}` | gauge | Soft inode limit (0 means unlimited). |
| `ext4_quota_user_hard_limit_inodes{mountpoint,uid,user}` | gauge | Hard inode limit (0 means unlimited). |
