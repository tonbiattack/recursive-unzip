// Package unzip は、ネストされたZIPを含めて安全に展開する処理を提供する。
package unzip

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
)

// maxExtractionWorkers は、1個のZIP内でファイルを並列展開するワーカー数の上限である。
// ディスクやネットワークドライブでは同時実行を増やしすぎると遅くなるため、上限を設ける。
const maxExtractionWorkers = 8

// ExistingDirPolicy は、展開先フォルダが既に存在する場合の扱いを表す。
type ExistingDirPolicy string

const (
	// Overwrite は既存フォルダを使い、同名ファイルをZIPの内容で置き換える。
	Overwrite ExistingDirPolicy = "overwrite"
	// Skip は既存フォルダに触れず、その最上位ZIPの処理を成功扱いで省略する。
	Skip ExistingDirPolicy = "skip"
	// Rename は " (2)"、" (3)" を付けた未使用の別名フォルダを作る。
	Rename ExistingDirPolicy = "rename"
)

// Options は展開処理の安全設定と出力方法をまとめる。
type Options struct {
	// DeleteZIP は、展開に成功したZIPを削除する明示的な指定である。
	DeleteZIP bool
	// DeleteNestedZIPs は、展開に成功した内部ZIPだけを削除し、最上位ZIPは残す指定である。
	DeleteNestedZIPs bool
	// Policy は既存の展開先フォルダに対する扱いである。
	Policy ExistingDirPolicy
	// Verbose は、展開された各ファイルのパスもログ出力するかを示す。
	Verbose bool
	// Logger は進捗とエラーを出力する先であり、nilの場合は出力を捨てる。
	Logger *log.Logger
}

// Result は、呼び出し元が指定した最上位ZIP 1件の処理結果を表す。
type Result struct {
	// Archive は処理した最上位ZIPのパスである。
	Archive string
	// Destination は最上位ZIPの展開先フォルダである。
	Destination string
	// ExtractedZIPs は最上位ZIPを含め、実際に展開できたZIPの数である。
	ExtractedZIPs int
	// ExtractedFiles は今回の展開で生成・上書きした通常ファイルの数であり、ZIP自体は数えない。
	ExtractedFiles int
	// Skipped は既存フォルダのスキップ設定により展開を行わなかったことを示す。
	Skipped bool
}

// BatchResult は、複数の最上位ZIPを処理した全体の集計結果を表す。
type BatchResult struct {
	// Results には成功またはスキップした最上位ZIPの詳細を格納する。
	Results []Result
	// Success は成功またはスキップとして完了した最上位ZIPの数である。
	Success int
	// Failed は展開先の決定や展開に失敗した最上位ZIPの数である。
	Failed int
}

// ProcessFiles は指定パスからZIPだけを選び、1件失敗しても後続の最上位ZIPを続けて処理する。
func ProcessFiles(paths []string, options Options) BatchResult {
	// 呼び出し元が省略した設定を安全な既定値で補う。
	options = normalizedOptions(options)
	batch := BatchResult{}

	for _, path := range paths {
		// ExplorerからZIP以外が渡ってもエラーにせず、対象外として無視する。
		if !isZIPPath(path) {
			continue
		}

		result, err := processArchive(path, options)
		if err != nil {
			// 最上位ZIP単位で失敗を隔離し、残りのZIPの処理を妨げない。
			options.Logger.Printf("[ERROR] %s: %v", path, err)
			batch.Failed++
			continue
		}

		batch.Results = append(batch.Results, result)
		batch.Success++
	}
	return batch
}

// normalizedOptions は、公開APIに渡された任意のOptionsを処理可能な状態へ正規化する。
func normalizedOptions(options Options) Options {
	if options.Policy == "" {
		// 意図しない削除や別名作成を避けるため、仕様どおり既定は上書きとする。
		options.Policy = Overwrite
	}
	if options.Logger == nil {
		// ライブラリ利用時にログ出力を強制しないため、nilは破棄用Loggerに置き換える。
		options.Logger = log.New(io.Discard, "", 0)
	}
	return options
}

// processArchive は1個の最上位ZIPを展開し、内部ZIPの再帰展開まで完了させる。
func processArchive(archivePath string, options Options) (Result, error) {
	// 相対パスに含まれる冗長な区切りを取り除き、ログと展開先の基準を統一する。
	archivePath = filepath.Clean(archivePath)
	if !isZIPPath(archivePath) {
		return Result{}, fmt.Errorf("ZIPファイルではありません")
	}

	// 存在しないパスやディレクトリ指定を、ZIPとして開く前に弾く。
	info, err := os.Stat(archivePath)
	if err != nil {
		return Result{}, err
	}
	if info.IsDir() {
		return Result{}, fmt.Errorf("ZIPファイルではありません")
	}

	options.Logger.Printf("[START] %s", archivePath)
	// 最上位ZIPにだけ、CLIで選択した既存フォルダポリシーを適用する。
	destination, skipped, err := destinationFor(archivePath, options.Policy)
	if err != nil {
		return Result{}, err
	}
	result := Result{Archive: archivePath, Destination: destination, Skipped: skipped}
	if skipped {
		options.Logger.Printf("[SKIP] %s -> %s (展開先フォルダが既に存在します)", filepath.Base(archivePath), destination)
		options.Logger.Printf("[DONE] %s", archivePath)
		return result, nil
	}

	outputs, err := extractOne(archivePath, destination, options)
	if err != nil {
		return Result{}, err
	}
	// 最上位ZIP自身も展開したZIPとして集計する。
	result.ExtractedZIPs++

	if options.DeleteZIP {
		// 削除は展開成功後に限る。展開に失敗した元データは必ず残す。
		if err := os.Remove(archivePath); err != nil {
			return Result{}, fmt.Errorf("展開後のZIP削除に失敗しました: %w", err)
		}
		options.Logger.Printf("[DELETE] %s", archivePath)
	}

	// 今回の展開で生成・上書きされたZIPだけをキューで再帰処理する。
	// 展開先に以前からある無関係なZIPは、対象にも削除対象にもしない。
	producedFiles := recordProducedFiles(make(map[string]struct{}), outputs)
	if err := processGeneratedZIPs(outputs, &result, options, producedFiles); err != nil {
		return Result{}, err
	}
	result.ExtractedFiles = countProducedRegularFiles(producedFiles)
	options.Logger.Printf("[DONE] %s", archivePath)
	return result, nil
}

// destinationFor は、ZIPと同じ親フォルダに作る展開先と、既存フォルダ時の扱いを決定する。
func destinationFor(archivePath string, policy ExistingDirPolicy) (string, bool, error) {
	// "images.zip" は "images" へ展開する。大文字拡張子もfilepath.Extで扱える。
	base := strings.TrimSuffix(filepath.Base(archivePath), filepath.Ext(archivePath))
	if base == "" || base == "." {
		return "", false, fmt.Errorf("展開先フォルダ名を決定できません")
	}
	candidate := filepath.Join(filepath.Dir(archivePath), base)

	info, err := os.Stat(candidate)
	if err == nil {
		// 同名の通常ファイルをフォルダとして扱うと破壊的なので、明示的に失敗させる。
		if !info.IsDir() {
			return "", false, fmt.Errorf("展開先パスがファイルとして存在します: %s", candidate)
		}
		switch policy {
		case Overwrite:
			return candidate, false, nil
		case Skip:
			return candidate, true, nil
		case Rename:
			// 既存の名前を壊さず、最初に空いている連番フォルダを選ぶ。
			for n := 2; ; n++ {
				renamed := fmt.Sprintf("%s (%d)", candidate, n)
				if _, statErr := os.Stat(renamed); errors.Is(statErr, os.ErrNotExist) {
					return renamed, false, nil
				} else if statErr != nil {
					return "", false, statErr
				}
			}
		default:
			return "", false, fmt.Errorf("不正な既存フォルダ処理モードです: %s", policy)
		}
	}
	// 存在しない以外のStat失敗（権限不足など）は、空きパスと誤認しない。
	if !errors.Is(err, os.ErrNotExist) {
		return "", false, err
	}
	return candidate, false, nil
}

// processGeneratedZIPs は、今回の展開で生成・上書きされたZIPだけをキューで再帰処理する。
// 待機中の同じパス（Windowsでは大文字小文字を同一視）は1件にまとめ、処理済みのパスが
// 後続の展開で再び上書きされた場合は改めて処理する。
func processGeneratedZIPs(initialOutputs []string, result *Result, options Options, producedFiles map[string]struct{}) error {
	queue := make([]string, 0)
	pending := make(map[string]struct{})
	var extractionErrors []error

	enqueue := func(outputs []string) {
		for _, output := range outputs {
			if !isZIPPath(output) {
				continue
			}
			key := pathKey(output)
			if _, alreadyPending := pending[key]; alreadyPending {
				continue
			}
			pending[key] = struct{}{}
			queue = append(queue, output)
		}
	}
	enqueue(initialOutputs)

	for len(queue) > 0 {
		archivePath := queue[0]
		queue = queue[1:]
		delete(pending, pathKey(archivePath))

		// 内部ZIPは親の展開結果の一部なので、常に既定の上書き展開とする。
		destination, _, err := destinationFor(archivePath, Overwrite)
		if err != nil {
			extractionErrors = append(extractionErrors, fmt.Errorf("内部ZIP %s の展開先を作成できません: %w", archivePath, err))
			continue
		}
		outputs, err := extractOne(archivePath, destination, options)
		if err != nil {
			extractionErrors = append(extractionErrors, fmt.Errorf("内部ZIP %s の展開に失敗しました: %w", archivePath, err))
			continue
		}
		result.ExtractedZIPs++
		recordProducedFiles(producedFiles, outputs)
		if options.DeleteZIP || options.DeleteNestedZIPs {
			// 内部ZIPは、展開成功後にだけ削除する。DeleteNestedZIPs時も最上位ZIPは残る。
			if err := os.Remove(archivePath); err != nil {
				extractionErrors = append(extractionErrors, fmt.Errorf("内部ZIP %s の削除に失敗しました: %w", archivePath, err))
				continue
			}
			options.Logger.Printf("[DELETE] %s", archivePath)
		}
		enqueue(outputs)
	}
	if len(extractionErrors) > 0 {
		// すべての内部ZIPを試行した後に、複数の失敗原因をまとめて最上位へ返す。
		return fmt.Errorf("内部ZIPの処理中に%d件のエラー: %w", len(extractionErrors), errors.Join(extractionErrors...))
	}
	return nil
}

// recordProducedFiles は、今回の展開で生成・上書きされた通常ファイルを重複なく記録する。
func recordProducedFiles(produced map[string]struct{}, outputs []string) map[string]struct{} {
	for _, output := range outputs {
		produced[pathKey(output)] = struct{}{}
	}
	return produced
}

// countProducedRegularFiles は、今回の展開で生成・上書きされた通常ファイルのうち、ZIP以外を数える。
func countProducedRegularFiles(produced map[string]struct{}) int {
	count := 0
	for path := range produced {
		if !isZIPPath(path) {
			count++
		}
	}
	return count
}

// extractOne は1個のZIPを展開先へ安全に展開する。
// 小さいファイルが多いZIPではファイルI/Oがネックになるため、安全性を保ったまま
// ディレクトリ検査をディレクトリ単位でキャッシュし、ファイルごとのLstatを省略する。
// さらに大きなZIPではファイル単位で並列展開して、ストレージの待ち時間を重ねる。
func extractOne(archivePath, destination string, options Options) ([]string, error) {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	if err := os.MkdirAll(destination, 0o755); err != nil {
		return nil, err
	}
	// 展開先自体が既存のシンボリックリンクでないことを最初に確認する。
	if err := ensureSafeDirectory(destination, destination); err != nil {
		return nil, fmt.Errorf("安全でない展開先フォルダ: %w", err)
	}
	options.Logger.Printf("[EXTRACT] %s -> %s", filepath.Base(archivePath), destination)

	// まず全エントリの安全性を検査する。展開を始める前にリンクや不正経路を弾くことで、
	// 危険なZIPを途中で停止させる振る舞いを維持する。
	plan, err := planExtraction(destination, reader.File)
	if err != nil {
		return nil, err
	}

	if err := runExtractionPlan(plan, options, extractionWorkers(plan.fileCount, plan.totalCompressedSize)); err != nil {
		return nil, err
	}
	return plan.outputPaths(), nil
}

// extractionWorkers は、並列展開するワーカー数を返す。
// ファイル数や圧縮データ量が少ないZIPでは並列化の固定費が上回るため、1に限定する。
// 書き込み先が独立し、十分な処理量があるときだけ並列化する。
func extractionWorkers(fileCount int, totalCompressedBytes uint64) int {
	if fileCount < 32 || totalCompressedBytes < 256*1024 {
		return 1
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 2 {
		return 1
	}
	if workers > maxExtractionWorkers {
		workers = maxExtractionWorkers
	}
	return workers
}

// plannedFile は、安全性を検査済みの通常ファイルエントリを表す。
type plannedFile struct {
	// file は読み出すZIPエントリである。
	file *zip.File
	// outputPath は、展開先内であることを確認済みの書き込み先である。
	outputPath string
}

// extractionPlan は、ZIP内のディレクトリと通常ファイルを検査した結果を表す。
type extractionPlan struct {
	root                string
	directories         []string
	groups              []plannedFileGroup
	fileCount           int
	totalCompressedSize uint64
}

// plannedFileGroup は同じ出力先へ書くエントリをアーカイブ順でまとめたものである。
// ZIPに同名エントリが重複する場合も、従来どおり順に処理して最後の内容を残す。
type plannedFileGroup struct {
	entries []plannedFile
}

// planExtraction は全エントリの安全性を先に検査し、展開計画を作る。
func planExtraction(destination string, files []*zip.File) (extractionPlan, error) {
	plan := extractionPlan{root: destination}
	seenDirectories := make(map[string]struct{})
	groupIndex := make(map[string]int)
	for _, file := range files {
		// ZIP内のリンクは、展開後に外部のパスを指し得るため作成しない。
		if file.Mode()&os.ModeSymlink != 0 {
			return extractionPlan{}, fmt.Errorf("シンボリックリンクのZIPエントリは許可されません: %q", file.Name)
		}
		outputPath, err := secureOutputPath(destination, file.Name)
		if err != nil {
			return extractionPlan{}, fmt.Errorf("危険なZIPエントリを拒否しました %q: %w", file.Name, err)
		}

		if file.FileInfo().IsDir() {
			plan.addDirectory(outputPath, seenDirectories)
			continue
		}
		parent := filepath.Dir(outputPath)
		plan.addDirectory(parent, seenDirectories)
		// 既存の出力先がシンボリックリンクなら、そのリンク先へ上書きしない。
		if info, err := os.Lstat(outputPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return extractionPlan{}, fmt.Errorf("シンボリックリンクへの上書きは許可されません: %s", outputPath)
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return extractionPlan{}, err
		}
		item := plannedFile{file: file, outputPath: outputPath}
		key := pathKey(outputPath)
		if index, ok := groupIndex[key]; ok {
			plan.groups[index].entries = append(plan.groups[index].entries, item)
		} else {
			groupIndex[key] = len(plan.groups)
			plan.groups = append(plan.groups, plannedFileGroup{entries: []plannedFile{item}})
		}
		plan.fileCount++
		plan.totalCompressedSize += file.CompressedSize64
	}
	return plan, nil
}

// pathKey は、展開後に同じファイルへ対応するパスをグループ化するための比較キーを返す。
// Windowsでは大文字小文字を区別しないため、大文字小文字を同じグループにまとめる。
func pathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// outputPaths は、展開計画に含まれる通常ファイルの最終的な出力先を重複なく返す。
// グループはアーカイブ順を保っているため、後から生成されたZIPの処理順も安定する。
func (p *extractionPlan) outputPaths() []string {
	outputs := make([]string, 0, len(p.groups))
	for _, group := range p.groups {
		if len(group.entries) > 0 {
			outputs = append(outputs, group.entries[0].outputPath)
		}
	}
	return outputs
}

// addDirectory は書き込むディレクトリを重複なく登録する。
func (p *extractionPlan) addDirectory(directory string, seen map[string]struct{}) {
	if _, ok := seen[directory]; ok {
		return
	}
	seen[directory] = struct{}{}
	p.directories = append(p.directories, directory)
}

// runExtractionPlan は準備済みのディレクトリを作成し、ファイルを並列または順次展開する。
func runExtractionPlan(plan extractionPlan, options Options, workers int) error {
	// 展開先または既存の中間ディレクトリがシンボリックリンクでないことを確認してから作成する。
	// 同じ中間ディレクトリを何度もLstatしないよう、確認済みのパスを記録する。
	checked := make(map[string]struct{})
	if err := ensureSafeDirectories(plan.root, plan.directories, checked); err != nil {
		return err
	}
	if len(plan.groups) == 0 {
		return nil
	}
	if workers <= 1 {
		for _, group := range plan.groups {
			if err := extractGroup(group, options); err != nil {
				return err
			}
		}
		return nil
	}

	var (
		next   atomic.Int64
		failed atomic.Bool
		mu     sync.Mutex
		first  error
	)
	worker := func() {
		for {
			if failed.Load() {
				return
			}
			index := int(next.Add(1) - 1)
			if index >= len(plan.groups) {
				return
			}
			if err := extractGroup(plan.groups[index], options); err != nil {
				failed.Store(true)
				mu.Lock()
				if first == nil {
					first = err
				}
				mu.Unlock()
			}
		}
	}
	var waitGroup sync.WaitGroup
	waitGroup.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer waitGroup.Done()
			worker()
		}()
	}
	waitGroup.Wait()
	if first != nil {
		return first
	}
	return nil
}

// extractGroup は同じ出力先へのファイルをアーカイブ順に書き込む。
func extractGroup(group plannedFileGroup, options Options) error {
	for _, item := range group.entries {
		if err := extractFile(item.file, item.outputPath); err != nil {
			return fmt.Errorf("%s: %w", item.file.Name, err)
		}
		if options.Verbose {
			options.Logger.Printf("[FILE] %s", item.outputPath)
		}
	}
	return nil
}

// ensureSafeDirectories は複数のディレクトリを順に安全に作成する。
// checked には確認済みのディレクトリを入れ、同じ経路を繰り返しLstatしない。
func ensureSafeDirectories(root string, directories []string, checked map[string]struct{}) error {
	for _, directory := range directories {
		if err := ensureSafeDirectoryCached(root, directory, checked); err != nil {
			return err
		}
	}
	return nil
}

// ensureSafeDirectoryCached は、checkedに記録済みの途中経路を再確認せずにディレクトリを検査・作成する。
func ensureSafeDirectoryCached(root, directory string, checked map[string]struct{}) error {
	relative, err := filepath.Rel(root, directory)
	if err != nil {
		return err
	}
	// root外のディレクトリを作る呼び出しは、内部バグまたは経路逸脱として拒否する。
	if relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) || filepath.IsAbs(relative) {
		return fmt.Errorf("展開先フォルダ外のディレクトリは許可されません")
	}

	current := root
	if _, ok := checked[current]; !ok {
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("シンボリックリンクは許可されません: %s", current)
		}
		if !info.IsDir() {
			return fmt.Errorf("ディレクトリではないパスが存在します: %s", current)
		}
		checked[current] = struct{}{}
	}
	if relative == "." {
		return nil
	}
	components := strings.Split(relative, string(os.PathSeparator))
	for _, component := range components {
		current = filepath.Join(current, component)
		if _, ok := checked[current]; ok {
			continue
		}
		// Lstatを使うことで、リンク先ではなくリンクそのもののモードを検査する。
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(current, 0o755); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("シンボリックリンクは許可されません: %s", current)
		} else if !info.IsDir() {
			return fmt.Errorf("ディレクトリではないパスが存在します: %s", current)
		}
		checked[current] = struct{}{}
	}
	return nil
}

// ensureSafeDirectory は必要なディレクトリを作り、root配下の途中成分にシンボリックリンクがないことを保証する。
func ensureSafeDirectory(root, directory string) error {
	return ensureSafeDirectoryCached(root, directory, make(map[string]struct{}))
}

// extractFile はZIPエントリの内容を全メモリへ読み込まず、出力ファイルへストリームコピーする。
func extractFile(file *zip.File, outputPath string) error {
	input, err := file.Open()
	if err != nil {
		return err
	}
	defer input.Close()

	// ZIPに権限情報がない場合は、通常ファイルとして安全な既定の0644を使う。
	mode := file.Mode()
	if mode == 0 {
		mode = 0o644
	}
	// O_TRUNCは上書きモードの同名ファイルをZIPの内容で置き換えるために必要である。
	output, err := os.OpenFile(outputPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	// 小さなファイルが大量にある場合に毎回32KiBのバッファを確保しないよう、再利用する。
	buffer := copyBufferPool.Get().(*[]byte)
	_, copyErr := io.CopyBuffer(output, input, *buffer)
	copyBufferPool.Put(buffer)
	// Closeの失敗も書き込み失敗として扱うため、Copyの後でも必ず検査する。
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// copyBuffer は extractFile が使うコピー用バッファの再利用プールである。
var copyBufferPool = sync.Pool{New: func() any {
	buffer := make([]byte, 32*1024)
	return &buffer
}}

// secureOutputPath は、Zip Slipを防ぐために絶対パスと展開先外へ出る相対パスを拒否する。
func secureOutputPath(destination, name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("空のエントリ名です")
	}
	// ZIPの標準区切りは'/'だが、Windows向けには'\\'を含む不正な経路も同じ基準で検査する。
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") || filepath.IsAbs(name) {
		return "", fmt.Errorf("絶対パスは許可されません")
	}
	// "C:" のようなドライブ指定は、Windowsで展開先を無視する可能性があるため明示的に拒否する。
	if len(name) >= 2 && name[1] == ':' {
		return "", fmt.Errorf("ドライブ指定は許可されません")
	}

	cleanName := filepath.Clean(filepath.FromSlash(name))
	if cleanName == "." || cleanName == string(os.PathSeparator) {
		return "", fmt.Errorf("不正なエントリ名です")
	}
	candidate := filepath.Join(destination, cleanName)
	relative, err := filepath.Rel(destination, candidate)
	if err != nil {
		return "", err
	}
	// Relの結果が".."から始まる場合は、正規化後も展開先の外へ出ている。
	if relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) || filepath.IsAbs(relative) {
		return "", fmt.Errorf("展開先フォルダ外への書き込みは許可されません")
	}
	return candidate, nil
}

// isZIPPath は拡張子の大文字小文字に関係なく、ZIPファイル名かを判定する。
func isZIPPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".zip")
}
