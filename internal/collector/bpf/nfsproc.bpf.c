// SPDX-License-Identifier: GPL-2.0
//
// Per-process NFS client accounting.
//
// rpc_run_task (sunrpc) starts every NFS RPC. It runs in the context of the
// task that needs the RPC: the process doing a stat(), open() or a read that
// misses the page cache (readahead included). Writeback and other async work
// run in kernel threads and are counted against those threads (uid 0).
//
// nfs_file_read / nfs_file_write are the read()/write() file operations of
// NFS files. Their return value is the bytes the process moved through the
// syscall, page-cache hits included.
//
// Struct layouts differ between kernels and live in module BTF (sunrpc, nfs),
// so the field offsets are not compiled in: the loader reads them from the
// running kernel's BTF and sets the constants below before loading.

#include <linux/bpf.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>

char LICENSE[] SEC("license") = "GPL";

volatile const __u32 off_setup_client;  // rpc_task_setup.rpc_client
volatile const __u32 off_setup_message; // rpc_task_setup.rpc_message
volatile const __u32 off_clnt_program;  // rpc_clnt.cl_program
volatile const __u32 off_program_name;  // rpc_program.name
volatile const __u32 off_message_proc;  // rpc_message.rpc_proc
volatile const __u32 off_message_argp;  // rpc_message.rpc_argp
volatile const __u32 off_procinfo_name; // rpc_procinfo.p_name
volatile const __u32 off_pgio_count;    // nfs_pgio_args.count

#define OP_LEN 24

struct op_key {
	__u32 tgid;
	__u32 uid;
	char op[OP_LEN];
};

struct op_val {
	__u64 count;
	__u64 bytes;
};

struct io_key {
	__u32 tgid;
	__u32 uid;
};

struct io_val {
	__u64 read_bytes;
	__u64 write_bytes;
};

struct {
	__uint(type, BPF_MAP_TYPE_HASH);
	__uint(max_entries, 65536);
	__type(key, struct op_key);
	__type(value, struct op_val);
} op_stats SEC(".maps");

struct {
	__uint(type, BPF_MAP_TYPE_HASH);
	__uint(max_entries, 16384);
	__type(key, struct io_key);
	__type(value, struct io_val);
} io_stats SEC(".maps");

static __always_inline void *read_ptr(const void *base, __u32 off)
{
	void *p = 0;
	if (base)
		bpf_probe_read_kernel(&p, sizeof(p), (const char *)base + off);
	return p;
}

SEC("fentry/rpc_run_task")
int BPF_PROG(rpc_run_task, const void *setup)
{
	void *clnt = read_ptr(setup, off_setup_client);
	void *program = read_ptr(clnt, off_clnt_program);
	const char *prog_name = read_ptr(program, off_program_name);
	if (!prog_name)
		return 0;

	// Only the NFS program; skip nfsacl, lockd, portmap, ...
	char prog[4] = {};
	if (bpf_probe_read_kernel_str(prog, sizeof(prog), prog_name) < 0)
		return 0;
	if (prog[0] != 'n' || prog[1] != 'f' || prog[2] != 's' || prog[3] != 0)
		return 0;

	void *msg = read_ptr(setup, off_setup_message);
	void *procinfo = read_ptr(msg, off_message_proc);
	const char *op_name = read_ptr(procinfo, off_procinfo_name);
	if (!op_name)
		return 0;

	struct op_key key = {};
	key.tgid = bpf_get_current_pid_tgid() >> 32;
	key.uid = (__u32)bpf_get_current_uid_gid();
	if (bpf_probe_read_kernel_str(key.op, sizeof(key.op), op_name) <= 0)
		return 0;

	// READ and WRITE carry an nfs_pgio_args; count is the bytes requested.
	__u64 bytes = 0;
	if ((key.op[0] == 'R' && key.op[1] == 'E' && key.op[2] == 'A' && key.op[3] == 'D' && key.op[4] == 0) ||
	    (key.op[0] == 'W' && key.op[1] == 'R' && key.op[2] == 'I' && key.op[3] == 'T' && key.op[4] == 'E' && key.op[5] == 0)) {
		void *args = read_ptr(msg, off_message_argp);
		__u32 count = 0;
		if (args)
			bpf_probe_read_kernel(&count, sizeof(count), (const char *)args + off_pgio_count);
		bytes = count;
	}

	struct op_val *val = bpf_map_lookup_elem(&op_stats, &key);
	if (!val) {
		struct op_val zero = {};
		bpf_map_update_elem(&op_stats, &key, &zero, BPF_NOEXIST);
		val = bpf_map_lookup_elem(&op_stats, &key);
		if (!val)
			return 0;
	}
	__sync_fetch_and_add(&val->count, 1);
	if (bytes)
		__sync_fetch_and_add(&val->bytes, bytes);
	return 0;
}

static __always_inline void add_io(long ret, int write)
{
	if (ret <= 0)
		return;

	struct io_key key = {};
	key.tgid = bpf_get_current_pid_tgid() >> 32;
	key.uid = (__u32)bpf_get_current_uid_gid();

	struct io_val *val = bpf_map_lookup_elem(&io_stats, &key);
	if (!val) {
		struct io_val zero = {};
		bpf_map_update_elem(&io_stats, &key, &zero, BPF_NOEXIST);
		val = bpf_map_lookup_elem(&io_stats, &key);
		if (!val)
			return;
	}
	if (write)
		__sync_fetch_and_add(&val->write_bytes, ret);
	else
		__sync_fetch_and_add(&val->read_bytes, ret);
}

SEC("fexit/nfs_file_read")
int BPF_PROG(nfs_file_read, void *iocb, void *to, long ret)
{
	add_io(ret, 0);
	return 0;
}

SEC("fexit/nfs_file_write")
int BPF_PROG(nfs_file_write, void *iocb, void *from, long ret)
{
	add_io(ret, 1);
	return 0;
}
