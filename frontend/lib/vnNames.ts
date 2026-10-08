// Accents for Vietnamese name syllables, for when a name is known only without them (the card's MRZ strip).
// For a spelling shared by several syllables the one most used in names is chosen (HUNG → HÙNG); the person
// checks the result before sending it.
const NAMES = `ÁI AN ÂN ANH ÁNH BA BÁ BẮC BẠCH BÁCH BẢN BANG BẰNG BẢO BẠO BÉ BẾ BÍCH BIÊN BÌNH BỐI BỒNG BỬU BÙI CA CẢ CÁC
CẦM CẨM CAN CẢNH CAO CÁT CẦU CHÁNH CHÂU CHI CHÍ CHIẾN CHIÊU CHINH CHÍNH CHU CHÚC CHUNG CHƯƠNG CÔNG CƯỜNG CÙ CÚC CUNG
DẠ DANH DĨ DIỄM DIỆN DIỆP DIỆU DINH DOÃN DU DŨ DUẨN DUNG DŨNG DƯƠNG DUY DUYÊN DUYỆT ĐẠI ĐAM ĐAN ĐÀN ĐĂNG ĐẠT ĐẮC
ĐÀO ĐẠO ĐẢM ĐIỀN ĐIỆP ĐINH ĐÌNH ĐÔ ĐỖ ĐOAN ĐOÀN ĐÔNG ĐỒNG ĐỨC ĐƯỜNG GẤM GIA GIANG GIÁP GIAO GIỚI HÀ HẠ HẢI HÀM HÂN
HẰNG HẠNH HÀO HẢO HẬU HIỀN HIỂN HIỆP HIẾU HIỂU HINH HÒA HOA HOÀI HOAN HOÀN HOÀNG HOẠT HỘI HỒNG HỢP HUÂN HUẤN HUỆ
HÙNG HƯNG HƯƠNG HƯỜNG HỮU HUY HUYỀN HUỲNH HY KẾ KHA KHẢI KHANG KHANH KHÁNH KHẮC KHAI KHIÊM KHOA KHÔI KHUÊ KHUYÊN KIỀU
KIÊN KIỆT KIM KỲ KÝ LÃ LẠC LAI LẠI LAM LÂM LAN LÂN LĂNG LÊ LỄ LỆ LI LIÊN LIỄU LINH LỘC LỢI LONG LỤA LUÂN LỰC LƯƠNG
LƯU LY LÝ MẠC MAI MẠNH MẬU MINH MỸ MY NĂNG NAM NGA NGÀ NGÂN NGHỊ NGHĨA NGỌC NGÔ NGUYÊN NGUYỄN NGUYỆT NHÃ NHÀN NHẬT
NHÂN NHI NHIÊN NHƯ NHUNG NINH NỮ OANH PHẠM PHAN PHÁP PHÁT PHI PHONG PHỤNG PHÚ PHÚC PHÙNG PHƯƠNG PHƯỢNG PHƯỚC QUÁCH
QUAN QUÂN QUANG QUẢNG QUẾ QUỐC QUÝ QUYÊN QUYỀN QUYẾT QUỲNH SANG SÂM SANG SƠN SONG SỸ SĨ TÀI TÂM TÂN TẤN TÀO THẠCH
THÁI THẮM THÂN THANH THÀNH THẢO THẮNG THẬP THI THỊ THIỆN THIÊN THỊNH THOA THOẠI THÔNG THU THƯ THUẬN THỦY THÚY THỤY
THƯƠNG THƯỞNG TIÊN TIẾN TIỆP TÍN TÌNH TỊNH TÔ TOÀN TOẢN TÔN TỐNG TRÀ TRẠCH TRÂM TRẦN TRANG TRÍ TRIỀU TRIỆU TRINH
TRỊNH TRỌNG TRUNG TRƯƠNG TRƯỜNG TÚ TUÂN TUẤN TUỆ TÙNG TƯỜNG TUYẾT TUYỀN TY UYÊN VÂN VĂN VĨ VIỆT VINH VĨNH VŨ VÕ VƯƠNG
VƯỢNG VY XUÂN YÊN YẾN`

function fold(s: string) {
  return s.normalize("NFD").replace(/[\u0300-\u036f]/g, "").replace(/Đ/g, "D").replace(/đ/g, "d").toUpperCase()
}

const byPlain = new Map<string, string>()
for (const w of NAMES.split(/\s+/)) if (w && !byPlain.has(fold(w))) byPlain.set(fold(w), w)

export function accentName(word: string): string {
  return byPlain.get(fold(word)) ?? word
}

// A plain-letter word that can be a Vietnamese syllable (onset, vowels, ending) — rules out MRZ noise like "BY".
const SYLLABLE = /^(NGH|NG|GH|GI|KH|PH|TH|TR|CH|NH|QU|[BCDGHKLMNPRSTVX])?(UYE|UYA|IEU|YEU|UOI|UOU|OAI|OAY|OEO|UAY|UYU|IE|YE|UO|UA|UE|UI|UY|OA|OE|OI|AI|AO|AU|AY|EO|EU|IA|IU|OU|UU|A|E|I|O|U|Y)(NG|NH|CH|[CMNPT])?$/
export function plainSyllable(word: string): boolean {
  return SYLLABLE.test(fold(word)) && (fold(word) !== "BY")
}
