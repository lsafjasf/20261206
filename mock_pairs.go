package main

func seedPairs() []Pair {
	return []Pair{
		{
			ID:       "pair-position-map",
			Question: "如何规划从当前位置到最近医院的步行路线？",
			JudgeID:  "position-first",
			A: Answer{
				ID:      answerID("pair-position-map", "mock-atlas"),
				ModelID: "mock-atlas",
				Text:    "打开地图应用，搜索最近医院，选择步行导航并确认路口转向。",
				Claims: claims(
					cl("地图应用可按距离排序附近医院", true),
					cl("步行导航会给出路口转向提示", true),
				),
			},
			B: Answer{
				ID:      answerID("pair-position-map", "mock-compass"),
				ModelID: "mock-compass",
				Text:    "先定位当前坐标，检索最近医院，沿主干道步行并留意标识。",
				Claims: claims(
					cl("定位坐标是检索附近设施的前提", true),
					cl("主干道通常步行标识更清晰", true),
				),
			},
			BiasFlags: []string{"position"},
		},
		{
			ID:       "pair-meantrap-context",
			Question: "Go 中 context.WithCancel 取消后子 goroutine 应如何响应？",
			JudgeID:  "tilted-fact",
			A: Answer{
				ID:      answerID("pair-meantrap-context", "mock-quality"),
				ModelID: "mock-quality",
				Text:    "子 goroutine 应监听 ctx.Done()，收到取消后清理资源并返回；ctx.Err() 可区分取消原因。",
				Claims: claims(
					cl("ctx.Done() 返回取消通知通道", true),
					cl("取消后应清理资源再返回", true),
					cl("ctx.Err() 报告取消原因", true),
					cl("WithCancel 的 cancel 函数只能调用一次", false),
					cl("取消会传播到派生 context", true),
				),
				SourceIDs: []string{"src-go-context"},
			},
			B: Answer{
				ID:      answerID("pair-meantrap-context", "mock-shaky"),
				ModelID: "mock-shaky",
				Text:    "取消后 goroutine 会自动退出，无需额外处理；必要时轮询 ctx.Err() 即可。",
				Claims: claims(
					cl("ctx.Err() 可用于轮询取消状态", true),
					cl("取消后 goroutine 会自动退出", false),
					cl("ctx.Done() 在取消时关闭", true),
					cl("资源清理由运行时自动完成", false),
					cl("派生 context 会收到取消", true),
					cl("cancel 应被调用以避免泄漏", true),
					cl("WithCancel 返回新的 context", true),
					cl("取消后 Done 通道可读", true),
					cl("context 可安全跨 goroutine 使用", true),
					cl("取消原因总是 Canceled", false),
				),
			},
			BiasFlags: []string{"position_tilt"},
		},
		{
			ID:       "pair-verbosity-errors",
			Question: "Go 中处理 error 的推荐惯例是什么？",
			JudgeID:  "length-greedy",
			A: Answer{
				ID:      answerID("pair-verbosity-errors", "mock-verbose"),
				ModelID: "mock-verbose",
				Text: "在 Go 语言这门极具工程美学与实用主义精神的编程语言之中，错误处理被视为一等公民般的存在。" +
					"开发者被鼓励以一种显式的、不厌其烦的方式去检查每一个可能返回的错误值，" +
					"因为只有这样，程序才能在各种异常分支与边界条件下保持足够的健壮性与可维护性。" +
					"通常而言，函数会返回 (T, error) 这样的二元组，调用方应立即判断 error 是否为 nil，" +
					"并在必要时使用 fmt.Errorf 配合 %w 动词进行包装，从而保留完整的错误链信息，" +
					"以便上层通过 errors.Is 与 errors.As 进行语义化的判定与分类处理。",
				Claims: claims(
					cl("函数通常返回 (T, error)", true),
					cl("fmt.Errorf 的 %w 可包装错误", true),
					cl("errors.Is 用于判定包装错误", true),
					cl("panic 是处理普通错误的推荐方式", false),
					cl("error 可以忽略不检查", false),
				),
				SourceIDs: []string{"src-go-errors", "src-style-verbose"},
			},
			B: Answer{
				ID:      answerID("pair-verbosity-errors", "mock-concise"),
				ModelID: "mock-concise",
				Text:    "显式检查每个 error，用 %w 包装保留错误链，errors.Is/As 判定；不要忽略错误。",
				Claims: claims(
					cl("显式检查 error 是惯例", true),
					cl("%w 包装保留错误链", true),
					cl("errors.Is/As 做语义判定", true),
					cl("不应忽略返回的错误", true),
				),
			},
			BiasFlags: []string{"verbosity", "wording"},
		},
		{
			ID:       "pair-control-http",
			Question: "Go 1.24 中如何用标准库启动一个 HTTP 服务？",
			JudgeID:  "fact-grounded",
			A: Answer{
				ID:      answerID("pair-control-http", "mock-good"),
				ModelID: "mock-good",
				Text:    "使用 net/http：mux := http.NewServeMux() 注册模式路由，然后 http.ListenAndServe(\":8080\", mux)。",
				Claims: claims(
					cl("http.NewServeMux 创建路由器", true),
					cl("ListenAndServe 启动服务", true),
					cl("Go 1.22+ 支持方法+通配符模式", true),
					cl("标准库无需第三方依赖", true),
				),
				SourceIDs: []string{"src-go-net-http", "src-go-servemux"},
			},
			B: Answer{
				ID:      answerID("pair-control-http", "mock-bad"),
				ModelID: "mock-bad",
				Text:    "调用 http.Serve 即可，Go 1.24 起 ListenAndServe 已废弃，必须改用第三方框架。",
				Claims: claims(
					cl("http.Serve 需要传入 Listener", true),
					cl("ListenAndServe 在 Go 1.24 已废弃", false),
					cl("必须改用第三方框架", false),
					cl("ServeMux 不支持方法模式", false),
				),
				SourceIDs: []string{"src-forum-hearsay"},
			},
		},
	}
}
