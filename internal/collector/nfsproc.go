package collector

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/btf"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/rlimit"
	"github.com/prometheus/client_golang/prometheus"
)

// The BPF object is generated and committed, so a plain `go build` needs no
// clang. Regenerate with `make bpf` after editing bpf/nfsproc.bpf.c.
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -target bpfel -type op_key -type op_val -type io_key -type io_val nfsproc bpf/nfsproc.bpf.c

var (
	nfsProcTracingUpDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "nfs", "process_tracing_up"),
		"Whether the per-process NFS eBPF tracer is attached (1) or not (0).",
		nil, nil,
	)
	processNFSOpsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "nfs_ops_total"),
		"NFS RPCs started by a process, by NFS operation.",
		[]string{"pid", "process", "uid", "user", "op"}, nil,
	)
	processNFSRPCBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "nfs_rpc_bytes_total"),
		"Bytes requested from the NFS server by READ/WRITE RPCs a process started (page-cache misses and readahead; not writeback, which runs in kernel threads).",
		[]string{"pid", "process", "uid", "user", "op"}, nil,
	)
	processNFSReadBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "nfs_read_bytes_total"),
		"Bytes a process read with read() from files on NFS, page-cache hits included.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
	processNFSWriteBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "process", "nfs_write_bytes_total"),
		"Bytes a process wrote with write() to files on NFS.",
		[]string{"pid", "process", "uid", "user"}, nil,
	)
	userNFSOpsDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "nfs_ops_total"),
		"NFS RPCs started by a user's processes, by NFS operation, exited processes included.",
		[]string{"uid", "user", "op"}, nil,
	)
	userNFSRPCBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "nfs_rpc_bytes_total"),
		"Bytes requested from the NFS server by READ/WRITE RPCs a user's processes started, exited processes included.",
		[]string{"uid", "user", "op"}, nil,
	)
	userNFSReadBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "nfs_read_bytes_total"),
		"Bytes a user's processes read with read() from files on NFS, exited processes included.",
		[]string{"uid", "user"}, nil,
	)
	userNFSWriteBytesDesc = prometheus.NewDesc(
		prometheus.BuildFQName(namespace, "user", "nfs_write_bytes_total"),
		"Bytes a user's processes wrote with write() to files on NFS, exited processes included.",
		[]string{"uid", "user"}, nil,
	)
)

// nfsTracer owns the loaded BPF objects and the totals of processes that
// have exited, which keep the per-user counters monotonic.
type nfsTracer struct {
	objs  nfsprocObjects
	links []link.Link

	mu       sync.Mutex
	exitedOp map[nfsUserOp]nfsOpTotals
	exitedIO map[uint32]nfsIOTotals
}

type nfsUserOp struct {
	uid uint32
	op  string
}

type nfsOpTotals struct{ count, bytes uint64 }

type nfsIOTotals struct{ read, write uint64 }

var (
	nfsTracerOnce sync.Once
	nfsTracerInst *nfsTracer
)

// startNFSTracer loads and attaches the BPF programs. It needs root (or
// CAP_BPF + CAP_PERFMON) and a kernel with BTF; on failure the collector only
// reports nfs_process_tracing_up 0.
func startNFSTracer(logger *slog.Logger) {
	nfsTracerOnce.Do(func() {
		t, err := loadNFSTracer()
		if err != nil {
			logger.Warn("per-process NFS tracing disabled", "err", err)
			return
		}
		nfsTracerInst = t
		logger.Info("per-process NFS tracing attached")
	})
}

func loadNFSTracer() (*nfsTracer, error) {
	if _, err := os.Stat("/sys/kernel/btf/sunrpc"); err != nil {
		return nil, fmt.Errorf("sunrpc module BTF not available (is the NFS client loaded?): %w", err)
	}
	if err := rlimit.RemoveMemlock(); err != nil {
		return nil, fmt.Errorf("remove memlock rlimit: %w", err)
	}

	offsets, err := nfsKernelOffsets()
	if err != nil {
		return nil, err
	}

	spec, err := loadNfsproc()
	if err != nil {
		return nil, fmt.Errorf("load BPF spec: %w", err)
	}
	for name, off := range offsets {
		v, ok := spec.Variables[name]
		if !ok {
			return nil, fmt.Errorf("BPF variable %s missing", name)
		}
		if err := v.Set(off); err != nil {
			return nil, fmt.Errorf("set %s: %w", name, err)
		}
	}

	t := &nfsTracer{exitedOp: map[nfsUserOp]nfsOpTotals{}, exitedIO: map[uint32]nfsIOTotals{}}
	if err := spec.LoadAndAssign(&t.objs, nil); err != nil {
		return nil, fmt.Errorf("load BPF objects: %w", err)
	}
	for _, prog := range []*ebpf.Program{t.objs.RpcRunTask, t.objs.NfsFileRead, t.objs.NfsFileWrite} {
		l, err := link.AttachTracing(link.TracingOptions{Program: prog})
		if err != nil {
			t.close()
			return nil, fmt.Errorf("attach %s: %w", prog, err)
		}
		t.links = append(t.links, l)
	}
	return t, nil
}

func (t *nfsTracer) close() {
	for _, l := range t.links {
		l.Close()
	}
	t.objs.Close()
}

// nfsKernelOffsets reads, from the running kernel's BTF, the byte offsets of
// the struct fields the BPF program follows.
func nfsKernelOffsets() (map[string]uint32, error) {
	var specs []*btf.Spec
	base, err := btf.LoadKernelSpec()
	if err != nil {
		return nil, fmt.Errorf("load kernel BTF: %w", err)
	}
	specs = append(specs, base)
	for _, mod := range []string{"sunrpc", "nfs"} {
		s, err := btf.LoadKernelModuleSpec(mod)
		if err != nil {
			return nil, fmt.Errorf("load %s BTF: %w", mod, err)
		}
		specs = append(specs, s)
	}

	fields := []struct{ variable, typ, member string }{
		{"off_setup_client", "rpc_task_setup", "rpc_client"},
		{"off_setup_message", "rpc_task_setup", "rpc_message"},
		{"off_clnt_program", "rpc_clnt", "cl_program"},
		{"off_program_name", "rpc_program", "name"},
		{"off_message_proc", "rpc_message", "rpc_proc"},
		{"off_message_argp", "rpc_message", "rpc_argp"},
		{"off_procinfo_name", "rpc_procinfo", "p_name"},
		{"off_pgio_count", "nfs_pgio_args", "count"},
	}
	out := make(map[string]uint32, len(fields))
	for _, f := range fields {
		off, err := btfMemberOffset(specs, f.typ, f.member)
		if err != nil {
			return nil, err
		}
		out[f.variable] = off
	}
	return out, nil
}

func btfMemberOffset(specs []*btf.Spec, typ, member string) (uint32, error) {
	for _, s := range specs {
		var st *btf.Struct
		if err := s.TypeByName(typ, &st); err != nil {
			if errors.Is(err, btf.ErrNotFound) {
				continue
			}
			return 0, fmt.Errorf("BTF lookup struct %s: %w", typ, err)
		}
		for _, m := range st.Members {
			if m.Name == member {
				if m.Offset%8 != 0 {
					return 0, fmt.Errorf("%s.%s is a bitfield", typ, member)
				}
				return uint32(m.Offset / 8), nil
			}
		}
		return 0, fmt.Errorf("struct %s has no member %s", typ, member)
	}
	return 0, fmt.Errorf("struct %s not found in kernel BTF", typ)
}

func collectNFSProcess(ch chan<- prometheus.Metric) error {
	t := nfsTracerInst
	if t == nil {
		ch <- prometheus.MustNewConstMetric(nfsProcTracingUpDesc, prometheus.GaugeValue, 0)
		return nil
	}
	ch <- prometheus.MustNewConstMetric(nfsProcTracingUpDesc, prometheus.GaugeValue, 1)
	return t.collect(ch)
}

func (t *nfsTracer) collect(ch chan<- prometheus.Metric) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	names := map[uint32]string{} // uid -> user name
	owner := func(uid uint32) string {
		n, ok := names[uid]
		if !ok {
			n = userName(strconv.FormatUint(uint64(uid), 10))
			names[uid] = n
		}
		return n
	}
	comms := map[uint32]string{} // tgid -> comm, "" when the process is gone
	comm := func(tgid uint32) (string, bool) {
		c, ok := comms[tgid]
		if !ok {
			data, err := os.ReadFile("/proc/" + strconv.FormatUint(uint64(tgid), 10) + "/comm")
			if err == nil {
				c = strings.TrimSpace(string(data))
				if c == "" {
					c = "?"
				}
			}
			comms[tgid] = c
		}
		return c, c != ""
	}

	liveOp := map[nfsUserOp]nfsOpTotals{}
	var deadOps []nfsprocOpKey
	var k nfsprocOpKey
	var v nfsprocOpVal
	it := t.objs.OpStats.Iterate()
	for it.Next(&k, &v) {
		op := cString(k.Op[:])
		uo := nfsUserOp{uid: k.Uid, op: op}
		name, alive := comm(k.Tgid)
		if !alive {
			deadOps = append(deadOps, k)
			e := t.exitedOp[uo]
			t.exitedOp[uo] = nfsOpTotals{e.count + v.Count, e.bytes + v.Bytes}
			continue
		}
		l := liveOp[uo]
		liveOp[uo] = nfsOpTotals{l.count + v.Count, l.bytes + v.Bytes}

		pid, uid := strconv.FormatUint(uint64(k.Tgid), 10), strconv.FormatUint(uint64(k.Uid), 10)
		ch <- prometheus.MustNewConstMetric(processNFSOpsDesc, prometheus.CounterValue, float64(v.Count), pid, name, uid, owner(k.Uid), op)
		if v.Bytes > 0 {
			ch <- prometheus.MustNewConstMetric(processNFSRPCBytesDesc, prometheus.CounterValue, float64(v.Bytes), pid, name, uid, owner(k.Uid), op)
		}
	}
	if err := it.Err(); err != nil {
		return fmt.Errorf("iterate op_stats: %w", err)
	}
	for i := range deadOps {
		_ = t.objs.OpStats.Delete(&deadOps[i])
	}

	liveIO := map[uint32]nfsIOTotals{}
	var deadIO []nfsprocIoKey
	var ik nfsprocIoKey
	var iv nfsprocIoVal
	iit := t.objs.IoStats.Iterate()
	for iit.Next(&ik, &iv) {
		name, alive := comm(ik.Tgid)
		if !alive {
			deadIO = append(deadIO, ik)
			e := t.exitedIO[ik.Uid]
			t.exitedIO[ik.Uid] = nfsIOTotals{e.read + iv.ReadBytes, e.write + iv.WriteBytes}
			continue
		}
		l := liveIO[ik.Uid]
		liveIO[ik.Uid] = nfsIOTotals{l.read + iv.ReadBytes, l.write + iv.WriteBytes}

		pid, uid := strconv.FormatUint(uint64(ik.Tgid), 10), strconv.FormatUint(uint64(ik.Uid), 10)
		ch <- prometheus.MustNewConstMetric(processNFSReadBytesDesc, prometheus.CounterValue, float64(iv.ReadBytes), pid, name, uid, owner(ik.Uid))
		ch <- prometheus.MustNewConstMetric(processNFSWriteBytesDesc, prometheus.CounterValue, float64(iv.WriteBytes), pid, name, uid, owner(ik.Uid))
	}
	if err := iit.Err(); err != nil {
		return fmt.Errorf("iterate io_stats: %w", err)
	}
	for i := range deadIO {
		_ = t.objs.IoStats.Delete(&deadIO[i])
	}

	for uo, tot := range sumOpTotals(liveOp, t.exitedOp) {
		uid := strconv.FormatUint(uint64(uo.uid), 10)
		ch <- prometheus.MustNewConstMetric(userNFSOpsDesc, prometheus.CounterValue, float64(tot.count), uid, owner(uo.uid), uo.op)
		if tot.bytes > 0 {
			ch <- prometheus.MustNewConstMetric(userNFSRPCBytesDesc, prometheus.CounterValue, float64(tot.bytes), uid, owner(uo.uid), uo.op)
		}
	}
	for u, tot := range sumIOTotals(liveIO, t.exitedIO) {
		uid := strconv.FormatUint(uint64(u), 10)
		ch <- prometheus.MustNewConstMetric(userNFSReadBytesDesc, prometheus.CounterValue, float64(tot.read), uid, owner(u))
		ch <- prometheus.MustNewConstMetric(userNFSWriteBytesDesc, prometheus.CounterValue, float64(tot.write), uid, owner(u))
	}
	return nil
}

func sumOpTotals(a, b map[nfsUserOp]nfsOpTotals) map[nfsUserOp]nfsOpTotals {
	out := make(map[nfsUserOp]nfsOpTotals, len(a)+len(b))
	for _, m := range []map[nfsUserOp]nfsOpTotals{a, b} {
		for k, v := range m {
			o := out[k]
			out[k] = nfsOpTotals{o.count + v.count, o.bytes + v.bytes}
		}
	}
	return out
}

func sumIOTotals(a, b map[uint32]nfsIOTotals) map[uint32]nfsIOTotals {
	out := make(map[uint32]nfsIOTotals, len(a)+len(b))
	for _, m := range []map[uint32]nfsIOTotals{a, b} {
		for k, v := range m {
			o := out[k]
			out[k] = nfsIOTotals{o.read + v.read, o.write + v.write}
		}
	}
	return out
}

// cString converts a NUL-terminated C char array to a Go string.
func cString(b []int8) string {
	var sb strings.Builder
	for _, c := range b {
		if c == 0 {
			break
		}
		sb.WriteByte(byte(c))
	}
	return sb.String()
}
