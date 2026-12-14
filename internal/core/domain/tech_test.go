package domain

import (
	"encoding/json"
	"testing"
)

func TestIsTechCategory(t *testing.T) {
	tech := []int{6, 7, 31, 39, 40, 41, 147, 151, 153, 154, 155, 156, 160, 754}
	for _, id := range tech {
		if !IsTechCategory(id) {
			t.Errorf("IsTechCategory(%d) = false, want true", id)
		}
	}
	nonTech := []int{0, 2, 18, 23, 24, 25, 29, 999}
	for _, id := range nonTech {
		if IsTechCategory(id) {
			t.Errorf("IsTechCategory(%d) = true, want false", id)
		}
	}
}

func TestExtractTechSpecs_RealPikTitles(t *testing.T) {
	intP := func(v int) *int { return &v }
	fltP := func(v float64) *float64 { return &v }

	cases := []struct {
		name  string
		title string
		want  TechSpecs
	}{
		{
			name:  "thinkpad_t14_full",
			title: `Lenovo ThinkPad T14 Gen 2 i5-1135G7 / 16GB DDR4 / 512GB NVMe / 14" FHD IPS`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1135G7", CPUGen: intP(11), RAMGB: intP(16), RAMType: "ddr4", SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(14), Resolution: "fhd", IPS: true},
		},
		{
			name:  "lenovo_bosnian_12gen",
			title: `Laptop Lenovo i5 1235U 12gen. 14" 256SSD 16GB RAM`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1235U", CPUGen: intP(12), RAMGB: intP(16), SSDGB: intP(256), StorageType: "ssd", DisplayInch: fltP(14)},
		},
		{
			name:  "dell_latitude_5420_model_guard",
			title: `Dell Latitude 5420 i5-1145G7 16GB 256GB NVMe 14" Full HD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1145G7", CPUGen: intP(11), RAMGB: intP(16), SSDGB: intP(256), StorageType: "nvme", DisplayInch: fltP(14), Resolution: "fhd"},
		},
		{
			name:  "dell_latitude_3510_model_guard",
			title: `Dell Latitude 3510 i5 10210U 8GB RAM 256GB SSD 15.6"`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-10210U", CPUGen: intP(10), RAMGB: intP(8), SSDGB: intP(256), StorageType: "ssd", DisplayInch: fltP(15.6)},
		},
		{
			name:  "hp_elitebook_840_g8_model_guard",
			title: `HP EliteBook 840 G8 i7-1165G7 16/512GB 14" FHD IPS`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-1165G7", CPUGen: intP(11), RAMGB: intP(16), SSDGB: intP(512), DisplayInch: fltP(14), Resolution: "fhd", IPS: true},
		},
		{
			name:  "hp_255_g10_ryzen",
			title: `HP 255 G10 Ryzen 5 7530U 16GB DDR4 512GB NVMe 15.6" FHD`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen5", CPUModel: "Ryzen 5 7530U", CPUGen: intP(7), RAMGB: intP(16), RAMType: "ddr4", SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "thinkpad_t480_8th_gen",
			title: `Lenovo ThinkPad T480 i5-8350U 16GB 256GB SSD 14" IPS Touch`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-8350U", CPUGen: intP(8), RAMGB: intP(16), SSDGB: intP(256), StorageType: "ssd", DisplayInch: fltP(14), IPS: true, Touch: true},
		},
		{
			name:  "thinkpad_p52_quadro_vram_trap",
			title: `Lenovo ThinkPad P52s i7-8650U Quadro P500 2GB 15.6" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-8650U", CPUGen: intP(8), DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "precision_quadro_p620_vram_trap",
			title: `Dell Precision 3551 i7-10750H Quadro P620 4GB 32GB DDR4 1TB NVMe`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-10750H", CPUGen: intP(10), RAMGB: intP(32), RAMType: "ddr4", SSDGB: intP(1000), StorageType: "nvme"},
		},
		{
			name:  "mx150_vram_trap_no_ram",
			title: `Lenovo ThinkPad T480 i5-8250U MX150 2GB 256GB SSD 14"`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-8250U", CPUGen: intP(8), SSDGB: intP(256), StorageType: "ssd", DisplayInch: fltP(14)},
		},
		{
			name:  "gtx_1650_vram_trap",
			title: `Asus ROG Strix i5-9300H GTX 1650 4GB 16GB RAM 512GB NVMe 15.6" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-9300H", CPUGen: intP(9), RAMGB: intP(16), SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "rtx_3060_vram_trap",
			title: `Lenovo Legion 5 Ryzen 7 5800H RTX 3060 6GB GDDR6 16GB DDR4 1TB SSD 15.6" 1920x1080`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen7", CPUModel: "Ryzen 7 5800H", CPUGen: intP(5), RAMGB: intP(16), RAMType: "ddr4", SSDGB: intP(1000), StorageType: "ssd", DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "rtx_4060_8gb_vram_trap_no_ram",
			title: `MSI Katana i7-13620H RTX 4060 8GB 1TB NVMe 15.6" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-13620H", CPUGen: intP(13), SSDGB: intP(1000), StorageType: "nvme", DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "rx_560_vram_trap",
			title: `Acer Nitro 5 Ryzen 5 3550H RX 560X 4GB 8GB DDR4 256GB NVMe`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen5", CPUModel: "Ryzen 5 3550H", CPUGen: intP(3), RAMGB: intP(8), RAMType: "ddr4", SSDGB: intP(256), StorageType: "nvme"},
		},
		{
			name:  "slash_16_512",
			title: `Lenovo ThinkPad T14s i5-10310U 16/512 14" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-10310U", CPUGen: intP(10), RAMGB: intP(16), SSDGB: intP(512), DisplayInch: fltP(14), Resolution: "fhd"},
		},
		{
			name:  "slash_8_256gb",
			title: `Dell Latitude 7400 i5-8365U 8/256GB 14" IPS`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-8365U", CPUGen: intP(8), RAMGB: intP(8), SSDGB: intP(256), DisplayInch: fltP(14), IPS: true},
		},
		{
			name:  "slash_32_1tb",
			title: `ThinkPad X1 Carbon Gen 10 i7-1260P 32/1TB 14" QHD IPS`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-1260P", CPUGen: intP(12), RAMGB: intP(32), SSDGB: intP(1000), DisplayInch: fltP(14), Resolution: "qhd", IPS: true},
		},
		{
			name:  "slash_16gb_512gb",
			title: `HP ProBook 450 G9 i5-1235U 16GB/512GB 15.6" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1235U", CPUGen: intP(12), RAMGB: intP(16), SSDGB: intP(512), DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "phone_slash_3_32gb",
			title: `Samsung Galaxy A20e (3/32 GB) - Neispravan ekran`,
			want:  TechSpecs{RAMGB: intP(3), SSDGB: intP(32)},
		},
		{
			name:  "phone_slash_2_16gb",
			title: `Xiaomi Redmi 6A 2/16 GB neispravan`,
			want:  TechSpecs{RAMGB: intP(2), SSDGB: intP(16)},
		},
		{
			name:  "bosnian_i5_11gen",
			title: `HP ProBook 450 G8 i5 11gen 16GB RAM 512GB NVMe 15,6" Full HD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUGen: intP(11), RAMGB: intP(16), SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "bosnian_i5_12_dot_gen",
			title: `Dell Inspiron 15 i5 12. gen 8GB DDR4 512GB SSD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUGen: intP(12), RAMGB: intP(8), RAMType: "ddr4", SSDGB: intP(512), StorageType: "ssd"},
		},
		{
			name:  "bosnian_gen_before_cpu",
			title: `Laptop HP 11. generacija i7 16GB 512GB SSD 14 incha`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUGen: intP(11), RAMGB: intP(16), SSDGB: intP(512), StorageType: "ssd", DisplayInch: fltP(14)},
		},
		{
			name:  "ryzen_pro_5850u",
			title: `Lenovo ThinkPad T14 Gen 2 Ryzen 7 PRO 5850U 16GB DDR4 512GB NVMe 14" FHD`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen7", CPUModel: "Ryzen 7 PRO 5850U", CPUGen: intP(5), RAMGB: intP(16), RAMType: "ddr4", SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(14), Resolution: "fhd"},
		},
		{
			name:  "ryzen_pro_4650u",
			title: `HP EliteBook 845 G7 AMD Ryzen 5 PRO 4650U 16/256 14" IPS`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen5", CPUModel: "Ryzen 5 PRO 4650U", CPUGen: intP(4), RAMGB: intP(16), SSDGB: intP(256), DisplayInch: fltP(14), IPS: true},
		},
		{
			name:  "ryzen_short_r5_5625u",
			title: `Lenovo IdeaPad 3 R5 5625U 16GB 512GB SSD 15.6" FHD`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen5", CPUModel: "Ryzen 5 5625U", CPUGen: intP(5), RAMGB: intP(16), SSDGB: intP(512), StorageType: "ssd", DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "ryzen_short_r7_6800h",
			title: `Asus TUF Gaming A15 R7-6800H 16GB DDR5 1TB NVMe 15.6"`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen7", CPUModel: "Ryzen 7 6800H", CPUGen: intP(6), RAMGB: intP(16), RAMType: "ddr5", SSDGB: intP(1000), StorageType: "nvme", DisplayInch: fltP(15.6)},
		},
		{
			name:  "ryzen_9_7940hs",
			title: `Asus ROG Zephyrus G14 Ryzen 9 7940HS 32GB LPDDR5X 1TB NVMe 14" QHD`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen9", CPUModel: "Ryzen 9 7940HS", CPUGen: intP(7), RAMGB: intP(32), RAMType: "lpddr5x", SSDGB: intP(1000), StorageType: "nvme", DisplayInch: fltP(14), Resolution: "qhd"},
		},
		{
			name:  "ryzen_3_3250u",
			title: `Lenovo V15 Ryzen 3 3250U 8GB RAM 256GB SSD 15.6"`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen3", CPUModel: "Ryzen 3 3250U", CPUGen: intP(3), RAMGB: intP(8), SSDGB: intP(256), StorageType: "ssd", DisplayInch: fltP(15.6)},
		},
		{
			name:  "ryzen_8840u",
			title: `HP Pavilion Plus 14 Ryzen 7 8840U 16GB LPDDR5 512GB NVMe 14" OLED`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen7", CPUModel: "Ryzen 7 8840U", CPUGen: intP(8), RAMGB: intP(16), RAMType: "lpddr5", SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(14), OLED: true},
		},
		{
			name:  "ryzen_bare_tier",
			title: `HP Laptop Ryzen 5 16GB RAM 512GB SSD 15.6"`,
			want:  TechSpecs{CPUVendor: "amd", CPUTier: "ryzen5", RAMGB: intP(16), SSDGB: intP(512), StorageType: "ssd", DisplayInch: fltP(15.6)},
		},
		{
			name:  "apple_m1_air",
			title: `Apple MacBook Air 13.3" M1 8GB 256GB SSD`,
			want:  TechSpecs{CPUVendor: "apple", CPUTier: "m1", CPUModel: "M1", CPUGen: intP(1), RAMGB: intP(8), SSDGB: intP(256), StorageType: "ssd", DisplayInch: fltP(13.3)},
		},
		{
			name:  "apple_m2_pro",
			title: `MacBook Pro 14" M2 Pro 16GB 512GB SSD`,
			want:  TechSpecs{CPUVendor: "apple", CPUTier: "m2", CPUModel: "M2 Pro", CPUGen: intP(2), RAMGB: intP(16), SSDGB: intP(512), StorageType: "ssd", DisplayInch: fltP(14)},
		},
		{
			name:  "apple_m3_max",
			title: `MacBook Pro 16" M3 Max 36GB RAM 1TB SSD`,
			want:  TechSpecs{CPUVendor: "apple", CPUTier: "m3", CPUModel: "M3 Max", CPUGen: intP(3), RAMGB: intP(36), SSDGB: intP(1000), StorageType: "ssd", DisplayInch: fltP(16)},
		},
		{
			name:  "apple_m4_air",
			title: `Apple MacBook Air M4 16/512GB 13.6"`,
			want:  TechSpecs{CPUVendor: "apple", CPUTier: "m4", CPUModel: "M4", CPUGen: intP(4), RAMGB: intP(16), SSDGB: intP(512), DisplayInch: fltP(13.6)},
		},
		{
			name:  "m2_ssd_not_apple_m2",
			title: `Lenovo ThinkPad L490 16GB RAM 512GB M2 SSD 14" FHD`,
			want:  TechSpecs{RAMGB: intP(16), SSDGB: intP(512), StorageType: "ssd", DisplayInch: fltP(14), Resolution: "fhd"},
		},
		{
			name:  "m2_nvme_not_apple_m2",
			title: `HP ProBook 640 G5 M2 NVMe 256GB 8GB DDR4`,
			want:  TechSpecs{RAMGB: intP(8), RAMType: "ddr4", SSDGB: intP(256), StorageType: "nvme"},
		},
		{
			name:  "intel_i9_14th_gen",
			title: `Asus ROG Strix Scar 18 i9-14900HX 32GB DDR5 2TB NVMe 18" QHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i9", CPUModel: "i9-14900HX", CPUGen: intP(14), RAMGB: intP(32), RAMType: "ddr5", SSDGB: intP(2000), StorageType: "nvme", DisplayInch: fltP(18), Resolution: "qhd"},
		},
		{
			name:  "intel_i3_1215u",
			title: `Acer Aspire 3 i3-1215U 8GB DDR4 256GB NVMe 15.6" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i3", CPUModel: "i3-1215U", CPUGen: intP(12), RAMGB: intP(8), RAMType: "ddr4", SSDGB: intP(256), StorageType: "nvme", DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "intel_i5_6300u_ddr3",
			title: `Dell Latitude E7470 i5-6300U 8GB DDR3 256GB SSD 14" HD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-6300U", CPUGen: intP(6), RAMGB: intP(8), RAMType: "ddr3", SSDGB: intP(256), StorageType: "ssd", DisplayInch: fltP(14), Resolution: "hd"},
		},
		{
			name:  "intel_i7_7500u",
			title: `HP EliteBook 840 G4 i7-7500U 16GB 512GB SSD 14"`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-7500U", CPUGen: intP(7), RAMGB: intP(16), SSDGB: intP(512), StorageType: "ssd", DisplayInch: fltP(14)},
		},
		{
			name:  "intel_i5_1035g1_ice_lake",
			title: `Lenovo IdeaPad 3 i5-1035G1 8GB 256GB NVMe 15.6"`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1035G1", CPUGen: intP(10), RAMGB: intP(8), SSDGB: intP(256), StorageType: "nvme", DisplayInch: fltP(15.6)},
		},
		{
			name:  "intel_i7_1355u_lpddr4x",
			title: `Dell XPS 13 i7-1355U 16GB LPDDR4X 512GB NVMe 13.4" 4K Touch`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-1355U", CPUGen: intP(13), RAMGB: intP(16), RAMType: "lpddr4x", SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(13.4), Resolution: "4k", Touch: true},
		},
		{
			name:  "uhd_3840x2160_oled",
			title: `Asus ZenBook 14 i7-1260P 16GB LPDDR5 1TB NVMe 14" 3840x2160 OLED`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-1260P", CPUGen: intP(12), RAMGB: intP(16), RAMType: "lpddr5", SSDGB: intP(1000), StorageType: "nvme", DisplayInch: fltP(14), Resolution: "4k", OLED: true},
		},
		{
			name:  "qhd_2560x1440_17_3",
			title: `Lenovo Legion 5 Pro i7-12700H 32GB DDR5 1024GB NVMe 17.3" 2560x1440 IPS`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-12700H", CPUGen: intP(12), RAMGB: intP(32), RAMType: "ddr5", SSDGB: intP(1000), StorageType: "nvme", DisplayInch: fltP(17.3), Resolution: "qhd", IPS: true},
		},
		{
			name:  "hdd_only_no_ssd",
			title: `HP 250 G6 i3-6006U 8GB RAM 1TB HDD 15.6" 1366x768`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i3", CPUModel: "i3-6006U", CPUGen: intP(6), RAMGB: intP(8), StorageType: "hdd", DisplayInch: fltP(15.6), Resolution: "hd"},
		},
		{
			name:  "ssd_prefix_ram_prefix",
			title: `Fujitsu Lifebook U749 i5-8265U RAM: 16GB SSD: 512GB 14" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-8265U", CPUGen: intP(8), RAMGB: intP(16), SSDGB: intP(512), StorageType: "ssd", DisplayInch: fltP(14), Resolution: "fhd"},
		},
		{
			name:  "bosnian_touch_ekran_na_dodir",
			title: `HP Envy x360 i5-1135G7 16GB 512GB NVMe 13.3" ekran na dodir`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1135G7", CPUGen: intP(11), RAMGB: intP(16), SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(13.3), Touch: true},
		},
		{
			name:  "typo_115_6_display_rejected",
			title: `Acer Aspire 5 i5-1135G7 8GB 512GB SSD 115.6"`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1135G7", CPUGen: intP(11), RAMGB: intP(8), SSDGB: intP(512), StorageType: "ssd"},
		},
		{
			name:  "typo_15gb_ram_accepted_in_range",
			title: `Dell Latitude 5410 i5-10310U 15GB RAM 256GB SSD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-10310U", CPUGen: intP(10), RAMGB: intP(15), SSDGB: intP(256), StorageType: "ssd"},
		},
		{
			name:  "bare_numbers_not_misclassified",
			title: `Lenovo L14 16 256 HP 15.6`,
			want:  TechSpecs{},
		},
		{
			name:  "bare_intel_core_i5",
			title: `Laptop Dell Core i5 8GB RAM 256GB SSD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", RAMGB: intP(8), SSDGB: intP(256), StorageType: "ssd"},
		},
		{
			name:  "24gb_ram_slash",
			title: `ThinkPad T14 i5-1245U 24/512 14" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1245U", CPUGen: intP(12), RAMGB: intP(24), SSDGB: intP(512), DisplayInch: fltP(14), Resolution: "fhd"},
		},
		{
			name:  "64gb_ram_2tb_nvme",
			title: `ThinkPad P16 i9-13950HX 64GB DDR5 2TB NVMe 16" 4K`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i9", CPUModel: "i9-13950HX", CPUGen: intP(13), RAMGB: intP(64), RAMType: "ddr5", SSDGB: intP(2000), StorageType: "nvme", DisplayInch: fltP(16), Resolution: "4k"},
		},
		{
			name:  "double_single_quote_display",
			title: `Lenovo ThinkPad X13 i5-10210U 16GB 256GB NVMe 13.3'' FHD IPS`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-10210U", CPUGen: intP(10), RAMGB: intP(16), SSDGB: intP(256), StorageType: "nvme", DisplayInch: fltP(13.3), Resolution: "fhd", IPS: true},
		},
		{
			name:  "inch_word_display",
			title: `HP EliteBook 850 G7 i7-10510U 16GB 512GB NVMe 15.6 inch`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-10510U", CPUGen: intP(10), RAMGB: intP(16), SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(15.6)},
		},
		{
			name:  "cpu_model_not_misparsed_as_ssd_and_ssd_before_ram",
			title: `LAPTOP LENOVO THINKPAD E570 i5-6200 SSD 120 RAM 8GB 15,6`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-6200", CPUGen: intP(6), RAMGB: intP(8), SSDGB: intP(120), StorageType: "ssd"},
		},
		{
			name:  "explicit_ssd_preferred_over_secondary_1tb_hdd",
			title: `Acer aspire e17 8GB/128GB SSD+1TB`,
			want:  TechSpecs{RAMGB: intP(8), SSDGB: intP(128), StorageType: "ssd"},
		},
		{
			name:  "slash_ssd_preferred_over_trailing_1tb",
			title: `Acer E5-774 i5-7200U/8/256/1tb/17.3" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-7200U", CPUGen: intP(7), RAMGB: intP(8), SSDGB: intP(256), DisplayInch: fltP(17.3), Resolution: "fhd"},
		},
		{
			name:  "double_slash_ram_storage_typo",
			title: `Dell latitude E5450 i5-5300U/8//500`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-5300U", CPUGen: intP(5), RAMGB: intP(8), SSDGB: intP(500)},
		},
		{
			name:  "amoled_samsung",
			title: `Samsung Galaxy Book3 Pro i7-1360P 16GB LPDDR5 512GB NVMe 14" AMOLED`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-1360P", CPUGen: intP(13), RAMGB: intP(16), RAMType: "lpddr5", SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(14), OLED: true},
		},
		{
			name:  "swap_clause_m1_and_touch_id_ignored",
			title: `Macbook Pro 2017 Touch ID MOZE ZAMJENA ZA M1 AIR`,
			want:  TechSpecs{},
		},
		{
			name:  "swap_clause_preserves_real_specs_before_it",
			title: `Dell Latitude 5420 i5-1135G7 16GB 256GB SSD zamjena za MacBook M2`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1135G7", CPUGen: intP(11), RAMGB: intP(16), SSDGB: intP(256), StorageType: "ssd"},
		},
		{
			name:  "touch_bar_and_touchpad_not_touchscreen",
			title: `MacBook Pro 13" M1 8GB 256GB SSD Touch Bar TouchPad`,
			want:  TechSpecs{CPUVendor: "apple", CPUTier: "m1", CPUModel: "M1", CPUGen: intP(1), RAMGB: intP(8), SSDGB: intP(256), StorageType: "ssd", DisplayInch: fltP(13)},
		},
		{
			name:  "uhd_intel_igpu_not_4k_resolution",
			title: `LAPTOP ASUS VIVOBOOK 17.3" I5-10210u; 8GB; Nvme; UHD INTRL`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-10210U", CPUGen: intP(10), RAMGB: intP(8), StorageType: "nvme", DisplayInch: fltP(17.3)},
		},
		{
			name:  "intel_uhd_620_graphics_not_4k_resolution",
			title: `HP ProBook 450 G7 i5-10210U 16GB 512GB NVMe Intel UHD Graphics 620 15.6" FHD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-10210U", CPUGen: intP(10), RAMGB: intP(16), SSDGB: intP(512), StorageType: "nvme", DisplayInch: fltP(15.6), Resolution: "fhd"},
		},
		{
			name:  "quote_decimal_display_15_6",
			title: `Laptop ACER Aspire i7-10510U 15"6 RAM-16GB SSD-256`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i7", CPUModel: "i7-10510U", CPUGen: intP(10), RAMGB: intP(16), SSDGB: intP(256), StorageType: "ssd", DisplayInch: fltP(15.6)},
		},
		{
			name:  "intel_spaced_g7_suffix",
			title: `Laptop/ tablet Dell 7320, i5-1140 G7, 8 RAM, 256 SSD, TOUCH`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-1140G7", CPUGen: intP(11), RAMGB: intP(8), SSDGB: intP(256), StorageType: "ssd", Touch: true},
		},
		{
			name:  "intel_bosnian_preposition_u_not_suffix",
			title: `Dell Latitude 5410 i5-10310 u odlicnom stanju 16GB 256GB SSD`,
			want:  TechSpecs{CPUVendor: "intel", CPUTier: "i5", CPUModel: "i5-10310", CPUGen: intP(10), RAMGB: intP(16), SSDGB: intP(256), StorageType: "ssd"},
		},
	}

	if len(cases) < 50 {
		t.Fatalf("expected at least 50 test cases, got %d", len(cases))
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractTechSpecs(Ad{Title: tc.title, CategoryID: 39}, nil)
			if tc.want.IsEmpty() {
				if got != nil {
					t.Fatalf("expected nil TechSpecs for %q, got %+v", tc.title, *got)
				}
				return
			}
			if got == nil {
				t.Fatalf("ExtractTechSpecs(%q) = nil, want %+v", tc.title, tc.want)
			}
			if got.CPUVendor != tc.want.CPUVendor {
				t.Errorf("CPUVendor = %q, want %q", got.CPUVendor, tc.want.CPUVendor)
			}
			if got.CPUTier != tc.want.CPUTier {
				t.Errorf("CPUTier = %q, want %q", got.CPUTier, tc.want.CPUTier)
			}
			if got.CPUModel != tc.want.CPUModel {
				t.Errorf("CPUModel = %q, want %q", got.CPUModel, tc.want.CPUModel)
			}
			if !eqIntPtr(got.CPUGen, tc.want.CPUGen) {
				t.Errorf("CPUGen = %v, want %v", fmtIntPtr(got.CPUGen), fmtIntPtr(tc.want.CPUGen))
			}
			if !eqIntPtr(got.RAMGB, tc.want.RAMGB) {
				t.Errorf("RAMGB = %v, want %v", fmtIntPtr(got.RAMGB), fmtIntPtr(tc.want.RAMGB))
			}
			if got.RAMType != tc.want.RAMType {
				t.Errorf("RAMType = %q, want %q", got.RAMType, tc.want.RAMType)
			}
			if !eqIntPtr(got.SSDGB, tc.want.SSDGB) {
				t.Errorf("SSDGB = %v, want %v", fmtIntPtr(got.SSDGB), fmtIntPtr(tc.want.SSDGB))
			}
			if got.StorageType != tc.want.StorageType {
				t.Errorf("StorageType = %q, want %q", got.StorageType, tc.want.StorageType)
			}
			if !eqFloatPtr(got.DisplayInch, tc.want.DisplayInch) {
				t.Errorf("DisplayInch = %v, want %v", got.DisplayInch, tc.want.DisplayInch)
			}
			if got.Resolution != tc.want.Resolution {
				t.Errorf("Resolution = %q, want %q", got.Resolution, tc.want.Resolution)
			}
			if got.IPS != tc.want.IPS {
				t.Errorf("IPS = %v, want %v", got.IPS, tc.want.IPS)
			}
			if got.OLED != tc.want.OLED {
				t.Errorf("OLED = %v, want %v", got.OLED, tc.want.OLED)
			}
			if got.Touch != tc.want.Touch {
				t.Errorf("Touch = %v, want %v", got.Touch, tc.want.Touch)
			}
		})
	}
}

func TestExtractTechSpecs_DetailPrecedence(t *testing.T) {
	ad := Ad{
		ID:         101,
		Title:      `Lenovo ThinkPad T14 14" IPS`,
		CategoryID: 39,
	}
	detail := &ListingDetail{
		ID:               101,
		Category:         Ref{ID: 39, Name: "Laptopi"},
		ShortDescription: "Odlican laptop, 512GB NVMe",
		Attributes: []Attribute{
			{Name: "Model procesora", Value: "Intel Core i5-1235U"},
			{Name: "RAM", Value: "16 GB"},
			{Name: "Tip RAM memorije", Value: "DDR4"},
			{Name: "Rezolucija", Value: "1920x1080"},
			{Name: "Touchscreen", Value: "Da"},
		},
	}
	got := ExtractTechSpecs(ad, detail)
	if got == nil {
		t.Fatal("expected TechSpecs, got nil")
	}
	if got.CPUModel != "i5-1235U" || got.CPUGen == nil || *got.CPUGen != 12 {
		t.Errorf("CPU = %+v", got)
	}
	if got.RAMGB == nil || *got.RAMGB != 16 || got.RAMType != "ddr4" {
		t.Errorf("RAM = %v %q", fmtIntPtr(got.RAMGB), got.RAMType)
	}
	if got.SSDGB == nil || *got.SSDGB != 512 || got.StorageType != "nvme" {
		t.Errorf("SSD = %v %q", fmtIntPtr(got.SSDGB), got.StorageType)
	}
	if got.DisplayInch == nil || *got.DisplayInch != 14 {
		t.Errorf("Display = %v", got.DisplayInch)
	}
	if got.Resolution != "fhd" || !got.IPS || !got.Touch {
		t.Errorf("Panel = res:%q ips:%v touch:%v", got.Resolution, got.IPS, got.Touch)
	}
}

func TestApplyFilters_TechFilters(t *testing.T) {
	ads := []Ad{
		{ID: 1, CategoryID: 39, Title: `ThinkPad T14 i5-1135G7 16GB DDR4 512GB NVMe 14" FHD`, Price: 550, Available: true, Status: "active"},
		{ID: 2, CategoryID: 39, Title: `ThinkPad T480 i5-8350U 8GB DDR4 256GB SSD 14"`, Price: 320, Available: true, Status: "active"},
		{ID: 3, CategoryID: 39, Title: `HP 255 G10 Ryzen 7 5825U 16GB DDR4 512GB NVMe 15.6"`, Price: 590, Available: true, Status: "active"},
		{ID: 4, CategoryID: 39, Title: `HP EliteBook 845 Ryzen 5 3500U 16GB DDR4 512GB SSD`, Price: 450, Available: true, Status: "active"},
		{ID: 5, CategoryID: 39, Title: `MacBook Air M2 16GB 512GB SSD`, Price: 1500, Available: true, Status: "active"},
		{ID: 6, CategoryID: 39, Title: `Dell XPS 15 i7-13700H 32GB DDR5 1TB NVMe`, Price: 2400, Available: true, Status: "active"},
	}
	for i := range ads {
		ads[i].Enrich()
	}

	minRAM := 16
	maxRAM := 16
	minSSD := 512
	minGen := 11
	res := ApplyFilters(ads, nil, ListingFilters{
		Availability: AvailabilityAvailable,
		MinRAMGB:     &minRAM,
		MaxRAMGB:     &maxRAM,
		MinSSDGB:     &minSSD,
		MinCPUGen:    &minGen,
		RAMType:      "ddr4",
	})
	// Expected: ID 1 (i5-1135G7, 16GB DDR4, 512GB) and ID 3 (Ryzen 7 5825U -> 5+6=11, 16GB DDR4, 512GB).
	// Excluded: ID 2 (8GB, 8th gen), ID 4 (Ryzen 3000 -> 3+6=9 < 11), ID 5 (no ddr4), ID 6 (32GB, ddr5).
	if len(res.Ads) != 2 || res.Ads[0].ID != 1 || res.Ads[1].ID != 3 {
		t.Fatalf("got IDs %v, want [1, 3]", adIDs(res.Ads))
	}

	// CPU filter with OR
	resCPU := ApplyFilters(ads, nil, ListingFilters{
		Availability: AvailabilityAvailable,
		CPU:          "ryzen7,m2",
	})
	if len(resCPU.Ads) != 2 || resCPU.Ads[0].ID != 3 || resCPU.Ads[1].ID != 5 {
		t.Fatalf("CPU filter got IDs %v, want [3, 5]", adIDs(resCPU.Ads))
	}

	// AMD 4000-series threshold
	ryzen4000 := 4000
	resRyzen := ApplyFilters(ads, nil, ListingFilters{
		Availability: AvailabilityAvailable,
		CPU:          "amd",
		MinCPUGen:    &ryzen4000,
	})
	if len(resRyzen.Ads) != 1 || resRyzen.Ads[0].ID != 3 {
		t.Fatalf("AMD 4000+ filter got IDs %v, want [3]", adIDs(resRyzen.Ads))
	}
}

func TestEnrichAndSearchItem_NonTechRegression(t *testing.T) {
	car := Ad{
		ID:         10,
		CategoryID: 18,
		Title:      "VW Golf 7 1.6 TDI 16GB USB",
		Price:      18000,
		Special: []SpecialLabel{
			{Label: "Godište", Value: 2016},
			{Label: "Kilometraža", Value: 180000},
			{Label: "Gorivo", Value: "Dizel"},
		},
	}
	car.Enrich()
	if car.Tech != nil {
		t.Fatalf("car.Tech should be nil for non-tech category 18, got %+v", car.Tech)
	}
	carItem := NewSearchItem(car, nil)
	if carItem.Tech != nil {
		t.Fatalf("carItem.Tech should be nil, got %+v", carItem.Tech)
	}
	rawCar, err := json.Marshal(carItem)
	if err != nil {
		t.Fatal(err)
	}
	if containsJSONKey(t, rawCar, "tech") {
		t.Errorf("non-tech SearchItem JSON should omit 'tech' key: %s", rawCar)
	}

	apt := Ad{
		ID:         20,
		CategoryID: 23,
		Title:      "Stan 64m2 centar",
		Price:      192000,
	}
	apt.Enrich()
	if apt.Tech != nil {
		t.Fatalf("apt.Tech should be nil for real estate category 23, got %+v", apt.Tech)
	}
	if apt.AreaM2 == nil || *apt.AreaM2 != 64 {
		t.Fatalf("apt.AreaM2 broken: %v", apt.AreaM2)
	}

	laptop := Ad{
		ID:         30,
		CategoryID: 39,
		Title:      `Lenovo ThinkPad T14 i5-1235U 16GB DDR4 512GB NVMe 14" FHD`,
		Price:      750,
	}
	laptop.Enrich()
	if laptop.Tech == nil || laptop.Tech.CPUModel != "i5-1235U" {
		t.Fatalf("laptop.Tech = %+v", laptop.Tech)
	}
	laptopItem := NewSearchItem(laptop, nil)
	rawLaptop, err := json.Marshal(laptopItem)
	if err != nil {
		t.Fatal(err)
	}
	if !containsJSONKey(t, rawLaptop, "tech") {
		t.Errorf("tech SearchItem JSON should include 'tech' key: %s", rawLaptop)
	}
}

func eqIntPtr(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func eqFloatPtr(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func fmtIntPtr(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func adIDs(ads []Ad) []int {
	out := make([]int, len(ads))
	for i, a := range ads {
		out[i] = a.ID
	}
	return out
}

func containsJSONKey(t *testing.T, raw []byte, key string) bool {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	_, ok := m[key]
	return ok
}

func TestExtractTechSpecsRegressions(t *testing.T) {
	intPtr := func(v int) *int { return &v }

	tests := []struct {
		name    string
		title   string
		wantRAM *int
		wantSSD *int
	}{
		{
			name:    "Quadro M2200 is not parsed as M.2 200GB SSD",
			title:   "Lenovo ThinkPad P51 4K / i7-7820HQ / 32GB / Quadro M2200",
			wantRAM: intPtr(32),
			wantSSD: nil,
		},
		{
			name:    "M.2 2280 form factor is not parsed as 2280GB SSD",
			title:   "ThinkPad T14 i5-1135G7 16GB M.2 2280 SSD 512GB",
			wantRAM: intPtr(16),
			wantSSD: intPtr(512),
		},
		{
			name:    "M.2 2280 alone does not set SSD capacity",
			title:   "ThinkPad T14 i5-1135G7 16GB M.2 2280",
			wantRAM: intPtr(16),
			wantSSD: nil,
		},
		{
			name:    "M.2 512GB with space still parses SSD capacity",
			title:   "Dell Latitude 5420 i5-1145G7 16GB M.2 512GB",
			wantRAM: intPtr(16),
			wantSSD: intPtr(512),
		},
		{
			name:    "Chromebook 32GB/4GB parses 4GB RAM and 32GB storage",
			title:   "Laptop lenovo 300e Chromebook 2nd Gen 32GB/4GB Ekran na dodir *s",
			wantRAM: intPtr(4),
			wantSSD: intPtr(32),
		},
		{
			name:    "Reversed 256GB/8GB parses 8GB RAM and 256GB storage",
			title:   "HP ProBook 256GB/8GB i5-10210U",
			wantRAM: intPtr(8),
			wantSSD: intPtr(256),
		},
		{
			name:    "Standard 32GB/256GB still parses 32GB RAM and 256GB SSD",
			title:   "Dell Latitude 5510 i5-10210U 32GB/256GB",
			wantRAM: intPtr(32),
			wantSSD: intPtr(256),
		},
		{
			name:    "Concatenated 8GBRAMDDR4 parses 8GB RAM",
			title:   "HP 255 G8 Ryzen 5 5500U 8GBRAMDDR4//SSD 256GB",
			wantRAM: intPtr(8),
			wantSSD: intPtr(256),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractTechSpecs(Ad{ID: 1, CategoryID: 39, Title: tc.title}, nil)
			if got == nil {
				t.Fatalf("ExtractTechSpecs(%q) = nil", tc.title)
			}
			if !eqIntPtr(got.RAMGB, tc.wantRAM) {
				t.Errorf("RAMGB = %v, want %v (title: %q)", fmtIntPtr(got.RAMGB), fmtIntPtr(tc.wantRAM), tc.title)
			}
			if !eqIntPtr(got.SSDGB, tc.wantSSD) {
				t.Errorf("SSDGB = %v, want %v (title: %q)", fmtIntPtr(got.SSDGB), fmtIntPtr(tc.wantSSD), tc.title)
			}
		})
	}

	// Verify ordinal Intel generations without "gen" (e.g. "i5 11th", "i5-11th", "i3 10TH").
	genCases := []struct {
		title    string
		wantTier string
		wantGen  int
	}{
		{"Laptop Dell latitude 5520 i5 11th", "i5", 11},
		{"LENOVO THINKBOOK G2 i5-11th", "i5", 11},
		{"ThinkPad L14 i5 10th 8GB 256GB", "i5", 10},
		{"LAPTOP LENOVO IP C340-14IML TOUCH I3 10TH REF", "i3", 10},
	}
	for _, tc := range genCases {
		got := ExtractTechSpecs(Ad{ID: 1, CategoryID: 39, Title: tc.title}, nil)
		if got == nil || got.CPUTier != tc.wantTier || got.CPUGen == nil || *got.CPUGen != tc.wantGen {
			t.Errorf("ExtractTechSpecs(%q) = %+v, want tier=%s gen=%d", tc.title, got, tc.wantTier, tc.wantGen)
		}
	}

	// Verify RAMType also extracted from concatenated 8GBRAMDDR4.
	gotConcat := ExtractTechSpecs(Ad{ID: 1, CategoryID: 39, Title: "HP 255 G8 Ryzen 5 5500U 8GBRAMDDR4//SSD 256GB"}, nil)
	if gotConcat == nil || gotConcat.RAMType != "ddr4" {
		t.Errorf("expected ram_type=ddr4 for 8GBRAMDDR4, got %+v", gotConcat)
	}
}

func TestMatchMinCPUGen(t *testing.T) {
	cases := []struct {
		name   string
		vendor string
		gen    int
		minGen int
		want   bool
	}{
		{"intel_8_matches_8", "intel", 8, 8, true},
		{"intel_7_fails_8", "intel", 7, 8, false},
		{"ryzen_2000_matches_8", "amd", 2, 8, true},
		{"ryzen_5000_matches_8", "amd", 5, 8, true},
		{"ryzen_2000_fails_9", "amd", 2, 9, false},
		{"ryzen_3000_matches_9", "amd", 3, 9, true},
		{"ryzen_4000_matches_10", "amd", 4, 10, true},
		{"ryzen_5000_matches_5000", "amd", 5, 5000, true},
		{"ryzen_4000_fails_5000", "amd", 4, 5000, false},
		{"ryzen_5000_matches_5", "amd", 5, 5, true},
		{"apple_m1_matches_8", "apple", 1, 8, true},
		{"apple_m1_matches_11", "apple", 1, 11, true},
		{"apple_m1_fails_12", "apple", 1, 12, false},
		{"apple_m2_matches_2", "apple", 2, 2, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := tc.gen
			got := MatchMinCPUGen(&TechSpecs{CPUVendor: tc.vendor, CPUGen: &g}, tc.minGen)
			if got != tc.want {
				t.Errorf("MatchMinCPUGen(%s gen=%d, minGen=%d) = %v, want %v", tc.vendor, tc.gen, tc.minGen, got, tc.want)
			}
		})
	}
}

func TestTechBugs_M2NotAreaM2_InvalidRAMTypo_FullDescriptionExtraction(t *testing.T) {
	// 1. Non-real-estate listing containing "256 M2 SSD" must never emit AreaM2 or PricePerM2.
	laptop := Ad{
		ID:         79165915,
		CategoryID: 39,
		Title:      "Dell Latitude 5320 FHD i5-1145G7; 16 GB DDR4 256 M2 SSD",
		Price:      499,
		Available:  true,
		Status:     "active",
	}
	laptop.Enrich()
	if laptop.AreaM2 != nil || laptop.PricePerM2 != nil {
		t.Fatalf("laptop must not get AreaM2/PricePerM2, got area=%v pm2=%v", laptop.AreaM2, laptop.PricePerM2)
	}
	item := NewSearchItem(laptop, nil)
	if item.AreaM2 != nil || item.PricePerM2 != nil {
		t.Fatalf("SearchItem for laptop must not get AreaM2/PricePerM2, got area=%v pm2=%v", item.AreaM2, item.PricePerM2)
	}
	if a := ExtractTitleAreaM2("Dell Latitude 5320 256 M2 SSD"); a != nil {
		t.Fatalf("ExtractTitleAreaM2 must ignore M.2 SSD even when category is unknown, got %v", *a)
	}

	// 2. Hydrated detail attributes + full description take precedence over a title typo
	// ("15GB RAM") and enrich TechSpecs (including RAMType from description) in ApplyFilters.
	typoAd := Ad{
		ID:         81308805,
		CategoryID: 39,
		Title:      "Dell Latitude 5420 | i5-1145G7 | 15GB RAM | 256GB SSD | FHD IPS",
		Price:      549,
		Available:  true,
		Status:     "active",
	}
	typoAd.Enrich()
	if typoAd.Tech == nil {
		t.Fatal("expected TechSpecs for laptop")
	}
	if typoAd.Tech.RAMType != "" {
		t.Fatalf("expected empty RAMType from title alone, got %q", typoAd.Tech.RAMType)
	}

	detail := &ListingDetail{
		ID:         81308805,
		CategoryID: 39,
		Available:  true,
		Status:     "active",
		Additional: Additional{Description: "<p>Memorija: 16GB DDR4 3200MHz</p>"},
		Attributes: []Attribute{{Code: "ram", Name: "RAM", Value: "16 GB"}},
	}
	minRAM := 16
	fres := ApplyFilters([]Ad{typoAd}, map[int]*ListingDetail{81308805: detail}, ListingFilters{
		Availability: AvailabilityAvailable,
		MinRAMGB:     &minRAM,
		RAMType:      "ddr4",
	})
	if len(fres.Ads) != 1 || fres.Ads[0].Tech == nil || fres.Ads[0].Tech.RAMGB == nil || *fres.Ads[0].Tech.RAMGB != 16 || fres.Ads[0].Tech.RAMType != "ddr4" {
		t.Fatalf("expected hydrated detail description + attrs to satisfy MinRAMGB=16 and RAMType=ddr4, got %+v", fres.Ads)
	}
}
