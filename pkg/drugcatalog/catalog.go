package drugcatalog

import "slices"

type CatalogItem struct {
	DrugID                   int64
	Name                     string   // 标准通用名（包1注入Prompt白名单；包2写入drugs表与Redis name_idx）
	Spec                     string   // 每盒规格，如 "0.25g*24粒/盒"
	UnitPriceCents           int64    // 单盒价格（分）
	InitialStock             int32    // 初始库存盒数
	ContraindicatedAllergens []string // 禁忌过敏原标准词，如 ["青霉素"]、["头孢"]、["磺胺"]
}

// Local fixtures only. Packaging, prices and allergy tags are simulated and
// incomplete. Do not use these entries for clinical decisions.
var catalog = []CatalogItem{
	{1, "阿莫西林胶囊", "0.25g*24粒/盒", 1800, 100, []string{"青霉素"}},
	{2, "氯雷他定片", "10片/盒", 1500, 100, []string{"氯雷他定"}},
	{3, "头孢克肟胶囊", "12粒/盒", 2300, 100, []string{"头孢"}},
	{4, "布洛芬缓释胶囊", "20粒/盒", 1600, 100, []string{"布洛芬"}},
	{5, "对乙酰氨基酚片", "12片/盒", 800, 100, []string{"对乙酰氨基酚"}},
	{6, "盐酸西替利嗪片", "12片/盒", 1200, 100, []string{"西替利嗪"}},
	{7, "维生素C片", "30片/盒", 600, 100, []string{"维生素C"}},
	{8, "维生素B1片", "30片/盒", 500, 100, []string{"维生素B1"}},
	{9, "维生素B2片", "30片/盒", 500, 100, []string{"维生素B2"}},
	{10, "蒙脱石散", "10袋/盒", 1100, 100, []string{"蒙脱石"}},
	{11, "奥美拉唑肠溶胶囊", "14粒/盒", 1900, 100, []string{"奥美拉唑"}},
	{12, "铝碳酸镁咀嚼片", "20片/盒", 2100, 100, []string{"铝碳酸镁"}},
	{13, "炉甘石洗剂", "1瓶/盒", 900, 100, []string{"炉甘石"}},
	{14, "莫匹罗星软膏", "1支/盒", 1800, 100, []string{"莫匹罗星"}},
	{15, "阿昔洛韦乳膏", "1支/盒", 1200, 100, []string{"阿昔洛韦"}},
	{16, "克霉唑乳膏", "1支/盒", 1000, 100, []string{"克霉唑"}},
	{17, "尿素乳膏", "1支/盒", 600, 100, []string{"尿素"}},
	{18, "红霉素软膏", "1支/盒", 500, 100, []string{"红霉素"}},
	{19, "盐酸氨溴索片", "20片/盒", 1400, 100, []string{"氨溴索"}},
	{20, "乙酰半胱氨酸颗粒", "10袋/盒", 1600, 100, []string{"乙酰半胱氨酸"}},
	{21, "阿奇霉素片", "6片/盒", 2000, 100, []string{"阿奇霉素"}},
	{22, "头孢氨苄胶囊", "24粒/盒", 1300, 100, []string{"头孢"}},
	{23, "盐酸二甲双胍片", "30片/盒", 1500, 100, []string{"二甲双胍"}},
	{24, "苯磺酸氨氯地平片", "14片/盒", 1600, 100, []string{"氨氯地平"}},
	{25, "阿托伐他汀钙片", "14片/盒", 2500, 100, []string{"阿托伐他汀"}},
	{26, "叶酸片", "30片/盒", 800, 100, []string{"叶酸"}},
	{27, "硫酸亚铁片", "30片/盒", 900, 100, []string{"硫酸亚铁"}},
	{28, "葡萄糖酸锌口服溶液", "10支/盒", 1700, 100, []string{"葡萄糖酸锌"}},
	{29, "氯化钠滴眼液", "1瓶/盒", 1200, 100, []string{"氯化钠"}},
	{30, "玻璃酸钠滴眼液", "1瓶/盒", 2400, 100, []string{"玻璃酸钠"}},
}

// All returns independent seed data for pharmacy and consult.
func All() []CatalogItem {
	items := slices.Clone(catalog)
	for i := range items {
		items[i].ContraindicatedAllergens = slices.Clone(items[i].ContraindicatedAllergens)
	}
	return items
}
