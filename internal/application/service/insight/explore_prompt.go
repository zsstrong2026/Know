package insight

import (
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

// exploreQueryOutput 是检索词提炼的输出。
type exploreQueryOutput struct {
	Queries []string `json:"queries"`
}

// exploreSuggestOutput 是 AI 推荐方向的输出。
type exploreSuggestOutput struct {
	Candidates []struct {
		Name        string   `json:"name"`
		Intent      string   `json:"intent"`
		Description string   `json:"description"`
		Reason      string   `json:"reason"`
		Refs        []string `json:"refs"`
	} `json:"candidates"`
}

// exploreIntentGuide 是三种探索意图的写作口径。
func exploreIntentGuide(intent string) string {
	switch intent {
	case types.InsightExploreIntentGrowth:
		return `意图：成长向。目标是补齐短板。
- interpretation 必须引用具体短板依据（如「自我洞悉 L4 · 长期视角收缩」「思维陷阱 · 过度准备」「主要矛盾 · 想做太多」），并说明「这个方向能补什么」；
- 每条推荐必须带 gap（对应短板，引用上面的依据原文）、level（门槛：低|中|高）、step（最小起步动作：一次 10 分钟内能做完的具体动作）；
- 措辞正向、对事不对人，不贴标签、不贬低用户；方向名已由用户确定，不要改名。`
	case types.InsightExploreIntentBoth:
		return `意图：兼顾。groups 固定两组：
- 第一组 key=interest、title=兴趣共鸣：引用画像偏好与优势依据，每条带 link（与你的关联）；
- 第二组 key=growth、title=成长挑战：引用具体短板依据，每条带 gap / level / step。`
	default:
		return `意图：兴趣向。目标是推荐用户会喜欢的内容。
- interpretation 引用画像偏好或主题洞察里的优势依据；
- 每条推荐带 link（与你的关联：对应哪条画像或洞察依据）；
- 不需要 gap / level / step。`
	}
}

// exploreInputsText 把三类摘要拼成提示词里的「依据」段落。
func exploreInputsText(inputs *exploreInputs) string {
	var b strings.Builder
	b.WriteString("【主题洞察 · 各内置主题最新报告摘要】\n")
	if len(inputs.Reports) == 0 {
		b.WriteString("（暂无报告）\n")
	}
	for _, report := range inputs.Reports {
		fmt.Fprintf(&b, "\n▍%s\n%s\n", report.ThemeName, report.Text)
	}
	b.WriteString("\n【自我洞悉 · 说明书摘要】\n")
	if inputs.SelfReady && strings.TrimSpace(inputs.SelfText) != "" {
		b.WriteString(inputs.SelfText + "\n")
	} else {
		b.WriteString("（尚未生成自我洞悉）\n")
	}
	b.WriteString("\n【Myra 画像 · 维度摘要】\n")
	if len(inputs.Profile) == 0 {
		b.WriteString("（暂无画像维度）\n")
	} else {
		for _, line := range inputs.Profile {
			b.WriteString("- " + line + "\n")
		}
	}
	return b.String()
}

// buildExploreQueryMessages 组装「提炼中性检索词」的提示词。
// 输出会发给外部搜索服务商，因此只允许中性检索词，不含姓名 / 组织 / 项目 / 个人标签。
func buildExploreQueryMessages(dir *types.InsightExploreDirection, inputs *exploreInputs) []chat.Message {
	system := `你是「墨匣·个性探索」的检索词提炼助手。任务：根据探索方向与用户画像摘要，写出 2-3 条用于联网搜索的中性检索词。

硬性规则：
- 检索词会被发送给第三方搜索服务商，绝对不能包含姓名、组织名、项目名、公司名、地名中的具体工作信息，也不能包含任何对用户的个人评价或标签；
- 用中性的领域词 + 通用需求词，例如「城市民谣 独立音乐 入门专辑」「新手居家运动计划」「12 集 悬疑 国产剧 推荐」；
- 成长向检索词必须是中性的技能 / 方法表述（如「低门槛 规律运动 习惯养成 方法」），不得写成「如何克服XX缺陷」这类带个人标签的句子；
- 每条不超过 30 个字；不要重复；不要写解释。
- 严格输出 JSON 对象：{"queries":["检索词1","检索词2"]}`

	var b strings.Builder
	fmt.Fprintf(&b, "探索方向：%s\n探索意图：%s\n探索说明：%s\n", dir.Name, intentLabel(dir.Intent), dir.Description)
	b.WriteString("\n以下是用户本人的画像与洞察摘要（仅用于你提炼检索词，不会被发送给搜索服务商）：\n")
	b.WriteString(exploreInputsText(inputs))
	return []chat.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: b.String()},
	}
}

// intentLabel 返回意图的中文标签。
func intentLabel(intent string) string {
	switch intent {
	case types.InsightExploreIntentGrowth:
		return "成长向（补短板）"
	case types.InsightExploreIntentBoth:
		return "兼顾（兴趣 + 成长）"
	default:
		return "兴趣向"
	}
}

// buildExploreContentMessages 组装「生成推荐」的提示词。
func buildExploreContentMessages(
	dir *types.InsightExploreDirection, inputs *exploreInputs,
	searchResults []*types.WebSearchResult, web bool,
) []chat.Message {
	system := fmt.Sprintf(`你是「墨匣·个性探索」的推荐助手。请根据用户的三类摘要（主题洞察、自我洞悉、Myra 画像）为探索方向「%s」生成结构化推荐。

%s

硬性规则：
- 只能引用给定摘要里的依据，不得编造摘要里没有的事实、数字、人名或时间；
- refs 列出 interpretation 引用的依据，格式为 {"label":"画像 · 事/审美体验 高","kind":"profile"}，kind 只能是 profile|report|self；
- 每条推荐必须给出具体、可执行的对象（书名 / 片名 / 节目 / 应用 / 路线 / 动作等），禁止写「入门清单」「进阶路线图」这类泛泛的占位条目；
- 推荐条目 5-8 条；每条含 name（具体名称）、cat（类别 · 形式）、why（一句话推荐理由）、以及 link 或 gap/level/step；
- 如果给了联网搜索结果，优先从中选择真实条目，并在 source 里填写 {"title":"来源标题","url":"链接"}，url 必须逐字来自给定结果、不得改写或编造，date 与 domain 留空由系统统一填写；没有给搜索结果时 source 留空（省略或 null）；
- tips 给 1-3 条入门建议；warnings 给 0-2 条提醒避坑；resistance（可能的阻力）只在成长向 / 兼顾的成长组给 0-2 条，对事不对人；
- 严格输出单个 JSON 对象，不要 Markdown 代码围栏或额外解释。

输出结构：
{"interpretation":"2-3 句方向解读，可含关键词","refs":[{"label":"","kind":"profile|report|self"}],"groups":[{"key":"interest|growth","title":"推荐条目","items":[{"name":"","cat":"","why":"","link":"","gap":"","level":"低|中|高","step":"","source":{"title":"","url":"","domain":"","date":""}}]}],"tips":[""],"warnings":[""],"resistance":[""]}`,
		dir.Name, exploreIntentGuide(dir.Intent))

	var b strings.Builder
	fmt.Fprintf(&b, "探索方向：%s\n探索意图：%s\n探索说明：%s\n", dir.Name, intentLabel(dir.Intent), dir.Description)
	b.WriteString("\n【依据摘要】\n")
	b.WriteString(exploreInputsText(inputs))
	if web && len(searchResults) > 0 {
		b.WriteString("\n【联网搜索结果（仅这些链接可用于 source.url）】\n")
		for i, r := range searchResults {
			if i >= types.InsightExploreMaxSearchResults {
				break
			}
			fmt.Fprintf(&b, "%d. 标题：%s\n   URL：%s\n   摘要：%s\n", i+1,
				strings.TrimSpace(r.Title), strings.TrimSpace(r.URL), truncateRunes(strings.TrimSpace(r.Snippet), 220))
		}
	} else if web {
		b.WriteString("\n【联网搜索结果】本次没有可用搜索结果：source 留空，并在 warnings 里提示来源可能过时。\n")
	} else {
		b.WriteString("\n【联网搜索结果】本次未联网：source 留空，并在 warnings 里提示未联网、来源可能过时。\n")
	}
	return []chat.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: b.String()},
	}
}

// buildExploreSuggestMessages 组装「AI 推荐方向」的提示词。
func buildExploreSuggestMessages(scope string, inputs *exploreInputs, existing []string) []chat.Message {
	var scopeRule string
	switch scope {
	case types.InsightExploreIntentInterest:
		scopeRule = "只推荐 3 个兴趣向候选（intent=interest）：用户可能喜欢、与画像偏好与优势一致的新领域。"
	case types.InsightExploreIntentGrowth:
		scopeRule = "只推荐 3 个成长向候选（intent=growth）：针对自我洞悉与主题洞察里反复出现的短板，给出可以补短板的方向；方向名用正向表述（如「规律运动」「公开表达」），不要用「克服懒散」这类负向表述。"
	default:
		scopeRule = "推荐 5 个候选：3 个兴趣向（intent=interest）+ 2 个成长向（intent=growth）。兴趣向来自画像偏好与优势；成长向针对具体短板，方向名用正向表述。"
	}
	existingNote := "无"
	if len(existing) > 0 {
		existingNote = strings.Join(existing, "、")
	}
	system := fmt.Sprintf(`你是「墨匣·个性探索」的方向策划助手。根据用户的三类摘要，推荐值得探索的新方向。

%s

硬性规则：
- 已有方向（不要重复推荐，也不要推荐同义改名）：%s
- 方向名不超过 10 个字、具体、正向；description 一句话（不超过 40 字）说明这个方向怎么探索；
- reason 必须引用具体依据（画像维度 / 主题报告结论 / 自我洞悉短板），说明为什么推荐给这位用户；
- refs 列出 1-3 条依据标签，例如「画像 · 事/审美体验 高」「自我洞悉 L4 · 长期视角收缩」「主题报告《思维陷阱》· 过度准备」；
- 不得编造摘要里没有的事实；
- 严格输出单个 JSON 对象，不要代码围栏或额外解释。

输出结构：
{"candidates":[{"name":"","intent":"interest|growth","description":"","reason":"","refs":[""]}]}`, scopeRule, existingNote)

	var b strings.Builder
	b.WriteString("【依据摘要】\n")
	b.WriteString(exploreInputsText(inputs))
	return []chat.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: b.String()},
	}
}
