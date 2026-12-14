package paradigm

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

type SupportModelType int

// UnknownModelType 表示未配置或未知的模型类型占位值（非任何具体模型常量）。
const UnknownModelType SupportModelType = -1

// DatasetOption 描述某个模型在配置中可用的数据集条目（含可选数据集级默认参数）。
type DatasetOption struct {
	Label  string                 `json:"label"`
	Value  string                 `json:"value"`
	Params map[string]interface{} `json:"params,omitempty"`
}

// ParamOption 描述 select 类型参数的枚举选项。
type ParamOption struct {
	Label string      `json:"label"`
	Value interface{} `json:"value"`
}

// ParamSpec 描述单个可配置合成参数的元信息（用于前端自动渲染表单与 Master 合并默认值）。
type ParamSpec struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Type        string        `json:"type"` // string | number | boolean | select
	Default     interface{}   `json:"default,omitempty"`
	Options     []ParamOption `json:"options,omitempty"`
	Description string        `json:"description,omitempty"`
}

// ModelConfig 描述 config.json 中单个合成模型的全部行为、数据集与参数属性（全部模型采用统一 Schema）。
type ModelConfig struct {
	ID                int                    `json:"id"`
	Name              string                 `json:"name"`
	Label             string                 `json:"label,omitempty"`
	TargetModel       string                 `json:"targetModel,omitempty"`
	Category          string                 `json:"category,omitempty"`
	CategoryLabel     string                 `json:"categoryLabel,omitempty"`
	OutputType        string                 `json:"outputType"`
	DatasetType       string                 `json:"datasetType,omitempty"`
	TaskExpireSeconds int                    `json:"taskExpireSeconds,omitempty"`
	ScheduleMode      string                 `json:"scheduleMode,omitempty"`
	MaxConcurrency    int                    `json:"maxConcurrency,omitempty"`
	IsPlatformSim     bool                   `json:"isPlatformSim,omitempty"`
	BytesPerRecord    int                    `json:"bytesPerRecord,omitempty"`
	ShowInStats       bool                   `json:"showInStats,omitempty"`
	ShowInCreate      bool                   `json:"showInCreate,omitempty"`
	Datasets          []DatasetOption        `json:"datasets,omitempty"`
	DefaultParams     map[string]interface{} `json:"defaultParams,omitempty"`
	ParamSpecs        []ParamSpec            `json:"paramSpecs,omitempty"`
}

type modelRegistryState struct {
	mu      sync.RWMutex
	ordered []ModelConfig
	byID    map[SupportModelType]ModelConfig
	byName  map[string]SupportModelType
}

var modelRegistry = &modelRegistryState{
	ordered: make([]ModelConfig, 0),
	byID:    make(map[SupportModelType]ModelConfig),
	byName:  make(map[string]SupportModelType),
}

// ParseModelOutputType 将配置字符串解析为 ModelOutputType。
func ParseModelOutputType(raw string) (ModelOutputType, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "DATAFRAME":
		return DATAFRAME, nil
	case "NETWORK":
		return NETWORK, nil
	default:
		return DATAFRAME, fmt.Errorf("unsupported model outputType %q", raw)
	}
}

// RegisterModelConfigs 用来自 config.json 的模型定义替换全局注册表。
func RegisterModelConfigs(configs []ModelConfig) error {
	ordered := make([]ModelConfig, 0, len(configs))
	byID := make(map[SupportModelType]ModelConfig, len(configs))
	byName := make(map[string]SupportModelType, len(configs))

	for idx, raw := range configs {
		cfg := raw
		cfg.Name = strings.TrimSpace(cfg.Name)
		if cfg.Name == "" {
			return fmt.Errorf("models[%d]: name is required", idx)
		}
		if cfg.ID < 0 || cfg.ID > 127 {
			return fmt.Errorf("models[%d] (%s): id %d out of tinyint range [0, 127]", idx, cfg.Name, cfg.ID)
		}
		if _, err := ParseModelOutputType(cfg.OutputType); err != nil {
			return fmt.Errorf("models[%d] (%s): %w", idx, cfg.Name, err)
		}
		cfg.OutputType = strings.ToUpper(strings.TrimSpace(cfg.OutputType))
		if cfg.Label == "" {
			cfg.Label = cfg.Name
		}
		if strings.TrimSpace(cfg.ScheduleMode) == "" {
			cfg.ScheduleMode = "distributed"
		} else {
			cfg.ScheduleMode = strings.ToLower(strings.TrimSpace(cfg.ScheduleMode))
		}
		if cfg.TaskExpireSeconds <= 0 {
			cfg.TaskExpireSeconds = 60
		}
		if cfg.BytesPerRecord <= 0 {
			cfg.BytesPerRecord = 256
		}
		if len(cfg.Datasets) > 0 {
			dsCopy := make([]DatasetOption, len(cfg.Datasets))
			copy(dsCopy, cfg.Datasets)
			cfg.Datasets = dsCopy
		}

		modelID := SupportModelType(cfg.ID)
		if prev, exists := byID[modelID]; exists {
			return fmt.Errorf("duplicate model id %d between %q and %q", cfg.ID, prev.Name, cfg.Name)
		}
		upperName := strings.ToUpper(cfg.Name)
		if _, exists := byName[upperName]; exists {
			return fmt.Errorf("duplicate model name %q", cfg.Name)
		}

		byID[modelID] = cfg
		byName[upperName] = modelID
		ordered = append(ordered, cfg)
	}

	modelRegistry.mu.Lock()
	modelRegistry.ordered = ordered
	modelRegistry.byID = byID
	modelRegistry.byName = byName
	modelRegistry.mu.Unlock()
	return nil
}

// TryModelTypeToString 安全查询模型名称。
func TryModelTypeToString(t SupportModelType) (string, bool) {
	modelRegistry.mu.RLock()
	cfg, ok := modelRegistry.byID[t]
	modelRegistry.mu.RUnlock()
	if !ok {
		return "", false
	}
	return cfg.Name, true
}

func ModelTypeToString(t SupportModelType) string {
	if name, ok := TryModelTypeToString(t); ok {
		return name
	}
	return fmt.Sprintf("UNKNOWN_%d", int(t))
}

// TryNameToModelType 按名称（忽略大小写）查询已注册模型类型；若配置了 targetModel 则解析为目标模型。
func TryNameToModelType(name string) (SupportModelType, bool) {
	key := strings.ToUpper(strings.TrimSpace(name))
	if key == "" {
		return UnknownModelType, false
	}
	modelRegistry.mu.RLock()
	defer modelRegistry.mu.RUnlock()
	id, ok := modelRegistry.byName[key]
	if !ok {
		return UnknownModelType, false
	}
	if cfg, exists := modelRegistry.byID[id]; exists && strings.TrimSpace(cfg.TargetModel) != "" {
		if targetID, targetOK := modelRegistry.byName[strings.ToUpper(strings.TrimSpace(cfg.TargetModel))]; targetOK {
			return targetID, true
		}
	}
	return id, true
}

func NameToModelType(name string) SupportModelType {
	if id, ok := TryNameToModelType(name); ok {
		return id
	}
	e := Error(RuntimeError, fmt.Sprintf("Unknown model type: %s", name))
	panic(e.Error())
}

func cloneDatasetOptions(src []DatasetOption) []DatasetOption {
	if len(src) == 0 {
		return nil
	}
	out := make([]DatasetOption, len(src))
	for i, ds := range src {
		copied := ds
		if len(ds.Params) > 0 {
			copied.Params = make(map[string]interface{}, len(ds.Params))
			for k, v := range ds.Params {
				copied.Params[k] = v
			}
		}
		out[i] = copied
	}
	return out
}

func cloneParamSpecs(src []ParamSpec) []ParamSpec {
	if len(src) == 0 {
		return nil
	}
	out := make([]ParamSpec, len(src))
	for i, sp := range src {
		copied := sp
		if len(sp.Options) > 0 {
			copied.Options = make([]ParamOption, len(sp.Options))
			copy(copied.Options, sp.Options)
		}
		out[i] = copied
	}
	return out
}

func cloneModelConfig(cfg ModelConfig) ModelConfig {
	copied := cfg
	copied.Datasets = cloneDatasetOptions(cfg.Datasets)
	copied.ParamSpecs = cloneParamSpecs(cfg.ParamSpecs)
	if len(cfg.DefaultParams) > 0 {
		copied.DefaultParams = make(map[string]interface{}, len(cfg.DefaultParams))
		for k, v := range cfg.DefaultParams {
			copied.DefaultParams[k] = v
		}
	}
	return copied
}

// GetModelConfig 返回指定模型的配置副本。
func GetModelConfig(t SupportModelType) (ModelConfig, bool) {
	modelRegistry.mu.RLock()
	cfg, ok := modelRegistry.byID[t]
	modelRegistry.mu.RUnlock()
	if !ok {
		return ModelConfig{}, false
	}
	return cloneModelConfig(cfg), true
}

// GetAllModelConfigs 返回所有已配置模型的有序副本（供 /models 接口返回）。
func GetAllModelConfigs() []ModelConfig {
	modelRegistry.mu.RLock()
	defer modelRegistry.mu.RUnlock()
	out := make([]ModelConfig, len(modelRegistry.ordered))
	for i, cfg := range modelRegistry.ordered {
		out[i] = cloneModelConfig(cfg)
	}
	return out
}

// MergeAndValidateModelParams 按统一优先级合并参数并校验必填项：
// model.DefaultParams -> paramSpecs[*].Default -> dataset.Params -> userParams。
func MergeAndValidateModelParams(t SupportModelType, userParams map[string]interface{}) (map[string]interface{}, error) {
	cfg, ok := GetModelConfig(t)
	if !ok {
		return nil, fmt.Errorf("unconfigured model type %d", int(t))
	}

	merged := make(map[string]interface{})
	for k, v := range cfg.DefaultParams {
		if v != nil {
			merged[k] = v
		}
	}
	for _, spec := range cfg.ParamSpecs {
		if spec.Key != "" && spec.Default != nil {
			merged[spec.Key] = spec.Default
		}
	}

	selectedDataset := ""
	if userParams != nil {
		if rawDS, exists := userParams["dataset"]; exists && rawDS != nil {
			selectedDataset = strings.TrimSpace(fmt.Sprintf("%v", rawDS))
		}
	}
	if selectedDataset == "" && len(cfg.Datasets) > 0 {
		selectedDataset = cfg.Datasets[0].Value
	}
	if selectedDataset != "" {
		merged["dataset"] = selectedDataset
		for _, ds := range cfg.Datasets {
			if ds.Value == selectedDataset {
				for k, v := range ds.Params {
					if v != nil {
						merged[k] = v
					}
				}
				break
			}
		}
	}

	for k, v := range userParams {
		if v == nil {
			continue
		}
		if s, isStr := v.(string); isStr && strings.TrimSpace(s) == "" {
			continue
		}
		merged[k] = v
	}

	return merged, nil
}

// GetModelOutputType 根据配置返回模型输出类型。
func GetModelOutputType(t SupportModelType) (ModelOutputType, error) {
	cfg, ok := GetModelConfig(t)
	if !ok {
		return DATAFRAME, fmt.Errorf("unconfigured model type %d", int(t))
	}
	return ParseModelOutputType(cfg.OutputType)
}

// GetModelDatasetType 返回配置中的业务数据分类（如“表格数据”“图数据”“时序数据”）。
func GetModelDatasetType(t SupportModelType) string {
	cfg, ok := GetModelConfig(t)
	if !ok {
		return ""
	}
	return cfg.DatasetType
}

// GetModelExpireDuration 返回配置中的任务超时时间。
func GetModelExpireDuration(t SupportModelType) time.Duration {
	cfg, ok := GetModelConfig(t)
	if !ok || cfg.TaskExpireSeconds <= 0 {
		return 60 * time.Second
	}
	return time.Duration(cfg.TaskExpireSeconds) * time.Second
}

// GetDefaultDataset 返回配置中该模型的默认数据集值（datasets 列表首项）。
func GetDefaultDataset(t SupportModelType) string {
	cfg, ok := GetModelConfig(t)
	if !ok || len(cfg.Datasets) == 0 {
		return ""
	}
	return cfg.Datasets[0].Value
}

// IsSingleNodeModel 判断该模型是否配置为单节点调度模式（scheduleMode == "single_node"）。
func IsSingleNodeModel(t SupportModelType) bool {
	cfg, ok := GetModelConfig(t)
	if !ok {
		return false
	}
	return cfg.ScheduleMode == "single_node"
}

// GetModelMaxConcurrency 返回模型配置的全局并发上限（0 表示不限）。
func GetModelMaxConcurrency(t SupportModelType) int {
	cfg, ok := GetModelConfig(t)
	if !ok || cfg.MaxConcurrency < 0 {
		return 0
	}
	return cfg.MaxConcurrency
}

// IsPlatformSimModel 判断该模型是否标记为平台推演/分析模型（isPlatformSim == true）。
func IsPlatformSimModel(t SupportModelType) bool {
	cfg, ok := GetModelConfig(t)
	if !ok {
		return false
	}
	return cfg.IsPlatformSim
}

// GetPlatformSimModelIDs 返回所有标记为平台推演模型的 ID 列表。
func GetPlatformSimModelIDs() []SupportModelType {
	modelRegistry.mu.RLock()
	defer modelRegistry.mu.RUnlock()
	ids := make([]SupportModelType, 0)
	for _, cfg := range modelRegistry.ordered {
		if cfg.IsPlatformSim {
			ids = append(ids, SupportModelType(cfg.ID))
		}
	}
	return ids
}

// GetDefaultPlatformSimModel 返回配置中首个平台推演模型。
func GetDefaultPlatformSimModel() (SupportModelType, bool) {
	ids := GetPlatformSimModelIDs()
	if len(ids) == 0 {
		return UnknownModelType, false
	}
	return ids[0], true
}

// GetStatsModelNames 返回配置中需要预置统计分组的模型名称列表（showInStats == true）。
func GetStatsModelNames() []string {
	modelRegistry.mu.RLock()
	defer modelRegistry.mu.RUnlock()
	names := make([]string, 0)
	for _, cfg := range modelRegistry.ordered {
		if cfg.ShowInStats {
			names = append(names, cfg.Name)
		}
	}
	return names
}

type ModelOutputType int // 模型输出类型
const (
	DATAFRAME ModelOutputType = iota // 表格数据
	NETWORK                          // 图数据
	// todo
)

func ModelOutputTypeToString(t ModelOutputType) string {
	switch t {
	case DATAFRAME:
		return "Dataframe"
	case NETWORK:
		return "Network"
	default:
		e := Error(RuntimeError, "Unknown output type")
		panic(e.Error())
	}
}
func ModelOutputTypeToFileExt(t ModelOutputType) string {
	switch t {
	case DATAFRAME:
		return "csv"
	case NETWORK:
		return "json"
	default:
		return "txt"
	}
}

type AnalysisType int

const (
	OrderDynamics AnalysisType = iota
	PriceSynthesis
	CrashRisk
	InvestorComposition
	PerformanceComparison
)

func (t AnalysisType) String() string {
	switch t {
	case OrderDynamics:
		return "order_dynamics"
	case PriceSynthesis:
		return "price_synthesis"
	case CrashRisk:
		return "crash_risk"
	case InvestorComposition:
		return "investor_composition"
	case PerformanceComparison:
		return "performance_comparison"
	default:
		return "unknown"
	}
}
