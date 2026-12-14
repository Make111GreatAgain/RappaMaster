package test

import (
	"BHLayer2Node/Collector"
	"BHLayer2Node/Network/HTTP"
	"BHLayer2Node/Query"
	"BHLayer2Node/paradigm"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-gota/gota/dataframe"
)

func TestModelConfigLoadsFromConfigJSONWithoutHardcodedDefaults(t *testing.T) {
	paradigm.InitGlobalLogWriter(t.TempDir(), true)
	cfgPath := filepath.Join("..", "config.json")
	cfg := paradigm.LoadBHLayer2NodeConfig(cfgPath)
	if len(cfg.Models) < 6 {
		t.Fatalf("expected at least 6 configured models in config.json, got %d", len(cfg.Models))
	}

	ggdsID, ok := paradigm.TryNameToModelType("GGDS")
	if !ok {
		t.Fatal("expected GGDS model to be registered from config.json")
	}
	if paradigm.ModelTypeToString(ggdsID) != "GGDS" {
		t.Fatalf("unexpected GGDS name: %s", paradigm.ModelTypeToString(ggdsID))
	}
	if got := paradigm.GetModelDatasetType(ggdsID); got != "图数据" {
		t.Fatalf("expected GGDS datasetType 图数据, got %q", got)
	}
	if got := paradigm.GetDefaultDataset(ggdsID); got != "fund_graph" {
		t.Fatalf("expected GGDS default dataset fund_graph, got %q", got)
	}
	if got := paradigm.GetModelExpireDuration(ggdsID); got != 120*time.Second {
		t.Fatalf("expected GGDS expire duration 120s, got %v", got)
	}
	if paradigm.IsSingleNodeModel(ggdsID) {
		t.Fatal("expected GGDS scheduleMode to be distributed")
	}

	task := paradigm.NewTask("SynthTask-ggds-1", "GGDS测试任务", ggdsID, 1000, map[string]interface{}{}, 5000, true)
	if task.OutputType != paradigm.DATAFRAME {
		t.Fatalf("expected GGDS task OutputType DATAFRAME, got %v", task.OutputType)
	}
	if ds := task.GetDataset(); ds != "fund_graph" {
		t.Fatalf("expected empty params dataset to fall back to configured default fund_graph, got %q", ds)
	}
}

func TestDynamicCustomModelWorksZeroCodeViaConfigFile(t *testing.T) {
	tmpDir := t.TempDir()
	tmpCfg := filepath.Join(tmpDir, "config.json")
	raw := `{
		"HttpPort": 18081,
		"Models": [
			{
				"id": 9,
				"name": "CUSTOM_GRAPH_SYNTH",
				"label": "自定义图模型",
				"category": "graph",
				"categoryLabel": "图数据",
				"outputType": "DATAFRAME",
				"datasetType": "图数据",
				"taskExpireSeconds": 333,
				"scheduleMode": "distributed",
				"maxConcurrency": 0,
				"isPlatformSim": false,
				"bytesPerRecord": 512,
				"showInStats": true,
				"showInCreate": true,
				"datasets": [
					{"label": "custom_ds", "value": "custom_ds_v1"}
				]
			}
		]
	}`
	if err := os.WriteFile(tmpCfg, []byte(raw), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	paradigm.LoadBHLayer2NodeConfig(tmpCfg)

	// 原有模型在未写入该配置文件时不应隐式存在（彻底无默认常量）
	if _, ok := paradigm.TryNameToModelType("CTGAN"); ok {
		t.Fatal("expected no implicit default CTGAN constant when omitted from config.json")
	}

	customID, ok := paradigm.TryNameToModelType("custom_graph_synth")
	if !ok || customID != paradigm.SupportModelType(9) {
		t.Fatalf("expected CUSTOM_GRAPH_SYNTH id=9, got ok=%v id=%d", ok, customID)
	}
	if got := paradigm.GetModelExpireDuration(customID); got != 333*time.Second {
		t.Fatalf("expected expire 333s, got %v", got)
	}

	statsModels := paradigm.GetStatsModelNames()
	if len(statsModels) != 1 || statsModels[0] != "CUSTOM_GRAPH_SYNTH" {
		t.Fatalf("unexpected stats models: %#v", statsModels)
	}

	// SynthTaskQuery 按自定义模型名过滤
	sq := Query.NewSynthTaskQuery()
	if !sq.ParseRawDataFromHttpEngine(map[interface{}]interface{}{"model": "CUSTOM_GRAPH_SYNTH"}) {
		t.Fatal("expected SynthTaskQuery to accept configured CUSTOM_GRAPH_SYNTH")
	}
	if sq.Filters.Model == nil || *sq.Filters.Model != customID {
		t.Fatalf("unexpected parsed model filter: %#v", sq.Filters.Model)
	}
	if sq.ParseRawDataFromHttpEngine(map[interface{}]interface{}{"model": "UNCONFIGURED_MODEL"}) {
		t.Fatal("expected SynthTaskQuery to reject unconfigured model")
	}
}

func TestHttpModelsEndpointAndCreateValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	paradigm.LoadBHLayer2NodeConfig(filepath.Join("..", "config.json"))

	engine := &HTTP.HttpEngine{}
	modelsSvc, err := engine.GetHttpService(HTTP.MODEL_CONFIGS)
	if err != nil {
		t.Fatalf("get MODEL_CONFIGS service: %v", err)
	}

	r := gin.New()
	r.GET(modelsSvc.Url, modelsSvc.Handler)

	req := httptest.NewRequest(http.MethodGet, "/models", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /models returned %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Status string `json:"status"`
		Data   struct {
			Models []paradigm.ModelConfig `json:"models"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal /models response: %v", err)
	}
	if resp.Status != "OK" || len(resp.Data.Models) == 0 {
		t.Fatalf("unexpected /models payload: %s", w.Body.String())
	}
	foundGGDS := false
	for _, m := range resp.Data.Models {
		if m.Name == "GGDS" {
			foundGGDS = true
			if len(m.Datasets) == 0 || m.Datasets[0].Value != "fund_graph" {
				t.Fatalf("expected GGDS datasets to start with fund_graph, got %#v", m.Datasets)
			}
		}
	}
	if !foundGGDS {
		t.Fatalf("expected GGDS in /models response: %s", w.Body.String())
	}

	// 验证 /create 对未配置模型返回 400 而非 panic
	createSvc, err := engine.GetHttpService(HTTP.INIT_TASK)
	if err != nil {
		t.Fatalf("get INIT_TASK service: %v", err)
	}
	r.POST(createSvc.Url, createSvc.Handler)
	badBody := strings.NewReader(`{"name":"bad","model":"NON_EXISTENT_MODEL","size":10,"isReliable":true}`)
	req2 := httptest.NewRequest(http.MethodPost, "/create", badBody)
	req2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unconfigured model, got %d: %s", w2.Code, w2.Body.String())
	}
}

func TestCollectorGGDSDataFrameRoundTrip(t *testing.T) {
	// 模拟 pandas DataFrame.to_json() 输出（含中文名称、空值 null、数值与整数编码）
	sampleJSON := []byte(`{
		"id": {"0": 10001, "1": 10002},
		"fund_name": {"0": "华夏稳健成长A", "1": "易方达科技蓝筹C"},
		"dur_year": {"0": 3.52, "1": 0.45},
		"yld_3y": {"0": 0.184, "1": null}
	}`)
	var raw map[string]map[string]interface{}
	if err := json.Unmarshal(sampleJSON, &raw); err != nil {
		t.Fatalf("unmarshal sample json: %v", err)
	}
	tr := &Collector.OutputTransformer{}
	df, err := tr.TransformDataFrame(raw)
	if err != nil {
		t.Fatalf("TransformDataFrame failed: %v", err)
	}
	if df.Nrow() != 2 || df.Ncol() != 4 {
		t.Fatalf("expected 2x4 dataframe, got %dx%d", df.Nrow(), df.Ncol())
	}
	csvBytes, ext, err := paradigm.DataToFile(df)
	if err != nil {
		t.Fatalf("DataToFile failed: %v", err)
	}
	if ext != "csv" || !strings.Contains(string(csvBytes), "华夏稳健成长A") {
		t.Fatalf("unexpected csv output (ext=%s): %s", ext, string(csvBytes))
	}
	var _ dataframe.DataFrame = df
}

func TestUnifiedParamSpecsMerge(t *testing.T) {
	if err := paradigm.RegisterModelConfigs([]paradigm.ModelConfig{
		{
			ID:         11,
			Name:       "UNIFIED_TEST_MODEL",
			OutputType: "DATAFRAME",
			Datasets: []paradigm.DatasetOption{
				{
					Label: "ds_a",
					Value: "ds_a",
					Params: map[string]interface{}{
						"batch_size": 64,
						"tag":        "from_dataset",
					},
				},
			},
			DefaultParams: map[string]interface{}{
				"batch_size": 32,
				"mode":       "fast",
			},
			ParamSpecs: []paradigm.ParamSpec{
				{Key: "batch_size", Label: "批大小", Type: "number", Default: 128},
				{Key: "token", Label: "扩展参数", Type: "string"},
			},
		},
	}); err != nil {
		t.Fatalf("register unified test model: %v", err)
	}
	modelID := paradigm.NameToModelType("UNIFIED_TEST_MODEL")

	// 验证合并优先级：defaultParams -> paramSpecs.default -> dataset.params -> userParams
	merged, err := paradigm.MergeAndValidateModelParams(modelID, map[string]interface{}{
		"token": "abc",
		"mode":  "accurate",
	})
	if err != nil {
		t.Fatalf("MergeAndValidateModelParams failed: %v", err)
	}
	if merged["dataset"] != "ds_a" {
		t.Fatalf("expected default dataset ds_a, got %#v", merged["dataset"])
	}
	if merged["batch_size"] != 64 {
		t.Fatalf("expected dataset param batch_size=64 to override model/spec defaults, got %#v", merged["batch_size"])
	}
	if merged["mode"] != "accurate" {
		t.Fatalf("expected user param mode=accurate to win, got %#v", merged["mode"])
	}
	if merged["tag"] != "from_dataset" || merged["token"] != "abc" {
		t.Fatalf("unexpected merged params: %#v", merged)
	}
}

