package cli

import (
	"context"
	"discforge/disc"
	"discforge/internal/app"
	"discforge/internal/buildinfo"
	"discforge/internal/storage"
	"discforge/internal/transfer"
	"discforge/mmc"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const help = `映刻 DiscForge
  discforge --help | --version | [镜像文件或草稿]
  discforge ls [--rock-ridge] 来源
  discforge extract [--rock-ridge] 来源 新目录
  discforge verify [--manifest SHA256SUMS | --against 镜像或设备] 来源
  discforge sum 来源 SHA256SUMS
  discforge iso --out 新镜像 [--format iso|udf1.02|udf1.50|udf2.00|udf2.01|udf2.50|udf2.60] [--label 卷标] [--vat] 文件或目录…
  discforge burn --target 光驱 --yes [--test-write] [--append] [--final] [--format 格式] 文件或目录…
  discforge burn --target 光驱 --yes --image 镜像或项目草稿
  discforge copy --target 目标光驱 --yes device:源光驱
  discforge report 光驱 新报告文件

来源可以是镜像、.dfproj 或 device:/dev/sr0、device:F:。光驱参数用系统名，如 /dev/sr0 或 F:。
verify 不指定参考时只检查可读性。默认新建 ISO9660，UDF 默认生成只读镜像。
burn --image 与 copy 将最新可见目录重新编排到空白数据盘，不复制引导区、音轨或历史。
追加仅用于本地文件，沿用原格式，重名时退出。写盘默认校验、不封盘。
刻录可选 --speed 0|-1|-2|2|4|8|16、--temp 绝对路径、--allow-nonstandard-bd。
后者允许蓝光使用 UDF 2.50 以外的版本，有兼容风险。试写需要光驱明确支持，仍会发送设备命令。
`

func Run(args []string, out, errOut io.Writer) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "--version", "-v":
		fmt.Fprintln(out, "DiscForge", buildinfo.Version)
	case "--help", "-h", "help":
		fmt.Fprint(out, help)
	case "ls", "extract", "verify", "sum", "iso", "burn", "copy", "report":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if e := execute(ctx, args, out, errOut); e != nil {
			if e == flag.ErrHelp {
				fmt.Fprint(out, help)
				return 0, true
			}
			fmt.Fprintln(errOut, "操作未完成", e)
			return 1, true
		}
	default:
		if !strings.HasPrefix(args[0], "-") && len(args) == 1 {
			return 0, false
		}
		fmt.Fprint(errOut, help)
		return 2, true
	}
	return 0, true
}

// Sample before throttling terminal output, so intermediate reports count
// toward the smoothed write speed even when they do not print a line.
func progressReporter(w io.Writer, clock func() time.Time) func(string, int64, int64, int64) {
	var last string
	var stamp time.Time
	var writeRate app.Rate
	return func(name string, n, total, oneX int64) {
		now := clock()
		if oneX > 0 {
			writeRate.Update(now, n, n == 0 || name != last)
		}
		if name == last && n != total && now.Sub(stamp) < time.Second {
			return
		}
		last, stamp = name, now
		if total <= 0 {
			fmt.Fprintln(w, name)
			return
		}
		var detail string
		if oneX > 0 {
			if rate, _ := writeRate.Estimate(now, n, total); rate > 0 {
				detail = "    " + app.WriteSpeed(rate, oneX)
			}
		}
		fmt.Fprintf(w, "%s  %d%%%s\n", name, n*100/total, detail)
	}
}

func execute(ctx context.Context, args []string, out, errors io.Writer) error {
	op := args[0]
	f := flag.NewFlagSet(op, flag.ContinueOnError)
	f.SetOutput(errors)
	f.Usage = func() {}
	var rr, yes, vat, appendMode, trial, seal, allow bool
	var manifest, against, output, format, label, target, image, temp string
	var speed int
	switch op {
	case "ls", "extract", "verify", "sum":
		f.BoolVar(&rr, "rock-ridge", false, "优先 Rock Ridge")
		if op == "verify" {
			f.StringVar(&manifest, "manifest", "", "校验清单")
			f.StringVar(&against, "against", "", "逐扇区比对")
		}
	case "burn", "copy", "iso":
		if op != "copy" {
			f.StringVar(&format, "format", "", "目标格式")
			f.StringVar(&label, "label", "", "卷标")
		}
		if op == "iso" {
			f.StringVar(&output, "out", "", "新镜像路径")
			f.BoolVar(&vat, "vat", false, "VAT")
		} else {
			f.StringVar(&target, "target", "", "目标光驱")
			f.BoolVar(&yes, "yes", false, "确认写入")
			f.BoolVar(&trial, "test-write", false, "试写")
			f.BoolVar(&seal, "final", false, "封盘")
			f.IntVar(&speed, "speed", 0, "速度")
			f.StringVar(&temp, "temp", "", "暂存目录")
			f.BoolVar(&allow, "allow-nonstandard-bd", false, "允许非标准蓝光 UDF 版本")
			if op == "burn" {
				f.StringVar(&image, "image", "", "读取项目或镜像")
				f.BoolVar(&appendMode, "append", false, "追加")
			}
		}
	}
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	// An explicitly empty reference (e.g. from an unset shell variable)
	// must not silently turn verification into a readability-only check.
	var empty string
	f.Visit(func(opt *flag.Flag) {
		if opt.Value.String() == "" {
			empty = opt.Name
		}
	})
	if empty != "" {
		return fmt.Errorf("--%s 不能为空", empty)
	}
	a := f.Args()
	usage := fmt.Errorf("参数不正确，请查看 --help")
	report := progressReporter(errors, time.Now)
	progress := disc.Progress(func(name string, n, total int64) { report(name, n, total, 0) })
	if op == "report" {
		if len(a) != 2 {
			return usage
		}
		d, e := mmc.Open(a[0], false)
		if e != nil {
			return e
		}
		defer d.Close()
		d.Context = ctx
		return storage.Output(ctx, a[1], func(w io.Writer) error { _, e := io.WriteString(w, d.SanitizedReport()); return e })
	}
	if op == "iso" || op == "burn" || op == "copy" {
		var v *disc.Volume
		opt := app.WriteOptions{Target: target, Trial: trial, Append: appendMode, Speed: speed, Final: seal, AllowNonstandardBD: allow, Progress: progress, WriteProgress: report, Temp: temp}
		if op != "iso" {
			if !yes || target == "" {
				return fmt.Errorf("操作光驱需要 --target 和 --yes 明确确认")
			}
			if trial && seal {
				return usage
			}
			switch speed {
			case -2, -1, 0, 2, 4, 8, 16:
			default:
				return usage
			}
			if temp == "" {
				opt.Temp = storage.PreferredStage(app.LoadPreferences().Stage)
			}
			if op == "copy" {
				if len(a) != 1 || !strings.HasPrefix(a[0], "device:") || strings.EqualFold(a[0], "device:"+target) {
					return usage
				}
				image = a[0]
				a = nil
			}
		} else if output == "" {
			return usage
		}
		if image != "" {
			if len(a) != 0 || appendMode || format != "" || label != "" || op == "burn" && strings.HasPrefix(image, "device:") {
				return usage
			}
			src, e := openSource(ctx, image, false, false, progress)
			if e != nil {
				return e
			}
			defer src.close()
			opt.CheckSource, opt.Source, v = src.check, src.device, src.v
		} else {
			if len(a) == 0 || appendMode && (format != "" || label != "") {
				return usage
			}
			if label == "" {
				label = "DiscForge"
			}
			v = disc.New("ISO", label)
			if format != "" && !strings.EqualFold(format, "ISO") {
				rev := map[string]int{"udf1.02": 0x102, "udf1.50": 0x150, "udf2.00": 0x200, "udf2.01": 0x201, "udf2.50": 0x250, "udf2.60": 0x260}[strings.ToLower(format)]
				if rev == 0 {
					return usage
				}
				if e := v.SetUDFRevision(rev); e != nil {
					return e
				}
			}
			v.Context, v.Progress = ctx, progress
			if e := v.Root.StageContext(ctx, a); e != nil {
				return e
			}
			if len(v.Root.Changes()) != 0 {
				return fmt.Errorf("存在需自动重命名的项目，请先在桌面程序确认")
			}
		}
		if op == "iso" {
			if vat && v.UDFRevision() < 0x200 {
				return fmt.Errorf("VAT 需要 UDF 2.00 或更高版本")
			}
			if v.Format == "UDF" && !vat {
				return v.MasterUDF(output)
			}
			return v.Save(output)
		}
		job := app.Start(ctx, transfer.Reading)
		defer job.Finish()
		controller := app.Controller{Devices: app.Native{}}
		if e := controller.Record(job, v, opt); e != nil {
			return e
		}
		if trial {
			fmt.Fprintln(out, "试写结束，未请求关闭会话")
		} else {
			fmt.Fprintln(out, "写入及回读校验通过")
		}
		return nil
	}
	two := op == "sum" || op == "extract"
	if two && len(a) != 2 || !two && len(a) != 1 || manifest != "" && against != "" || against != "" && rr {
		return usage
	}
	src, e := openSource(ctx, a[0], rr, against != "", progress)
	if e != nil {
		return e
	}
	defer src.close()
	switch op {
	case "ls":
		e = list(out, src.v.Root, "")
	case "extract":
		e = extract(src.v, a[1])
	case "sum":
		_, e = src.v.WithSourceCheck(src.check).SaveManifest(a[1])
		return e
	case "verify":
		var n int
		var summary string
		if against != "" {
			ref, x := openSource(ctx, against, false, true, progress)
			if x != nil {
				return x
			}
			defer ref.close()
			e = disc.CompareSectors(ctx, src.raw, src.bytes, ref.raw, ref.bytes, progress)
			if e == nil {
				e = ref.check()
			}
			summary = fmt.Sprintf("%d 个扇区一致", src.bytes/disc.B)
		} else if manifest != "" {
			n, e = src.v.CheckManifest(manifest)
			summary = fmt.Sprintf("%d 个文件 SHA-256 一致", n)
		} else {
			n, e = src.v.VerifyContents()
			summary = fmt.Sprintf("%d 个文件均可读取，未比对摘要", n)
		}
		if e == nil {
			if e = src.check(); e == nil {
				fmt.Fprintln(out, summary)
			}
		}
		return e
	}
	if e != nil {
		return e
	}
	return src.check()
}
