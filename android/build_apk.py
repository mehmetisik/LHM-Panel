#!/usr/bin/env python3
"""
LHM Panel APK oluşturucu — Android SDK olmadan.
- AndroidManifest.xml (binary XML)
- classes.dex  (WebView açan Activity + prompt("lhm:ui:N") ile tam ekranı açıp kapatan
                WebChromeClient alt sınıfı; elle derlenmiş Dalvik bayt kodu)
- resources.arsc (yalnızca uygulama simgesi)
- assets/index.html
İmzalama jarsigner (v1) ile ayrıca yapılır.
"""
import hashlib, io, struct, sys, zipfile, zlib

PKG = "tr.lhm.panel"
CLS = "Ltr/lhm/panel/MainActivity;"
CHROME = "Ltr/lhm/panel/Chrome;"       # WebChromeClient alt sınıfı (sayfa → telefon köprüsü)
UI_PREFIX = "lhm:ui:"                   # sayfa: prompt("lhm:ui:" + systemUiVisibility bayrakları)
START_URL = "file:///android_asset/index.html"

# --------------------------------------------------------------------------
# yardımcılar
def uleb(n):
    out = bytearray()
    while True:
        b = n & 0x7F; n >>= 7
        if n: out.append(b | 0x80)
        else: out.append(b); return bytes(out)

def align(buf, n=4):
    while len(buf) % n: buf.append(0)

def mutf8(s):
    out = bytearray()
    for ch in s:
        c = ord(ch)
        if c == 0: out += b'\xc0\x80'
        elif c < 0x80: out.append(c)
        elif c < 0x800: out += bytes([0xC0 | (c >> 6), 0x80 | (c & 0x3F)])
        else: out += bytes([0xE0 | (c >> 12), 0x80 | ((c >> 6) & 0x3F), 0x80 | (c & 0x3F)])
    return bytes(out)

# --------------------------------------------------------------------------
# DEX
def build_dex():
    T = {  # kısa ad -> tanımlayıcı
        'Activity': 'Landroid/app/Activity;',
        'Context': 'Landroid/content/Context;',
        'Bundle': 'Landroid/os/Bundle;',
        'View': 'Landroid/view/View;',
        'Window': 'Landroid/view/Window;',
        'WCC': 'Landroid/webkit/WebChromeClient;',
        'WS': 'Landroid/webkit/WebSettings;',
        'WV': 'Landroid/webkit/WebView;',
        'String': 'Ljava/lang/String;',
        'Main': CLS,
        'Chrome': CHROME,
        'JPR': 'Landroid/webkit/JsPromptResult;',
        'Integer': 'Ljava/lang/Integer;',
        'V': 'V', 'Z': 'Z', 'I': 'I',
    }
    PROMPT = ['WV', 'String', 'String', 'String', 'JPR']
    # (sınıf, ad, dönüş, [parametreler])
    METHODS = [
        ('Activity', '<init>', 'V', []),
        ('Activity', 'onCreate', 'V', ['Bundle']),
        ('Activity', 'setContentView', 'V', ['View']),
        ('Activity', 'getWindow', 'Window', []),
        ('Activity', 'requestWindowFeature', 'Z', ['I']),
        ('Window', 'addFlags', 'V', ['I']),
        ('Window', 'setStatusBarColor', 'V', ['I']),
        ('WCC', '<init>', 'V', []),
        ('WS', 'setJavaScriptEnabled', 'V', ['Z']),
        ('WS', 'setDomStorageEnabled', 'V', ['Z']),
        ('WS', 'setAllowFileAccess', 'V', ['Z']),
        ('WS', 'setAllowFileAccessFromFileURLs', 'V', ['Z']),
        ('WS', 'setAllowUniversalAccessFromFileURLs', 'V', ['Z']),
        ('WS', 'setMixedContentMode', 'V', ['I']),
        ('WS', 'setUserAgentString', 'V', ['String']),
        ('WS', 'getUserAgentString', 'String', []),
        ('WV', '<init>', 'V', ['Context']),
        ('WV', 'getSettings', 'WS', []),
        ('WV', 'loadUrl', 'V', ['String']),
        ('WV', 'setWebChromeClient', 'V', ['WCC']),
        ('WV', 'setBackgroundColor', 'V', ['I']),
        ('String', 'concat', 'String', ['String']),
        ('Main', '<init>', 'V', []),
        ('Main', 'onCreate', 'V', ['Bundle']),
        # Sayfa → telefon köprüsü: prompt("lhm:ui:<sayı>") ile tam ekran (systemUiVisibility)
        ('WCC', 'onJsPrompt', 'Z', PROMPT),
        ('Chrome', '<init>', 'V', []),
        ('Chrome', 'onJsPrompt', 'Z', PROMPT),
        ('String', 'startsWith', 'Z', ['String']),
        ('String', 'substring', 'String', ['I']),
        ('Integer', 'parseInt', 'I', ['String']),
        ('View', 'setSystemUiVisibility', 'V', ['I']),
        ('JPR', 'confirm', 'V', []),
    ]
    shorty_of = lambda r, ps: ''.join(('L' if len(T[x]) > 1 else T[x]) for x in [r] + ps)
    CONST_STRINGS = [START_URL, ' LHMPanelApp', UI_PREFIX]

    strings = set(T.values()) | {m[1] for m in METHODS} | set(CONST_STRINGS)
    strings |= {shorty_of(m[2], m[3]) for m in METHODS}
    strings = sorted(strings, key=lambda s: [ord(c) for c in s])
    sidx = {s: i for i, s in enumerate(strings)}

    types = sorted(set(T.values()), key=lambda d: sidx[d])
    tidx = {d: i for i, d in enumerate(types)}

    protos = sorted({(m[2], tuple(m[3])) for m in METHODS},
                    key=lambda p: (tidx[T[p[0]]], [tidx[T[x]] for x in p[1]]))
    pidx = {p: i for i, p in enumerate(protos)}

    meths = sorted(METHODS, key=lambda m: (tidx[T[m[0]]], sidx[m[1]], pidx[(m[2], tuple(m[3]))]))
    midx = {(m[0], m[1]): i for i, m in enumerate(meths)}
    M = lambda c, n: midx[(c, n)]
    S = lambda s: sidx[s]
    Ty = lambda k: tidx[T[k]]

    # --- bayt kodu ----------------------------------------------------------
    def i35c(op, regs, idx):          # invoke-* {regs}, meth@idx
        r = list(regs) + [0] * (5 - len(regs))
        return [(len(regs) << 12) | (r[4] << 8) | op, idx, (r[3] << 12) | (r[2] << 8) | (r[1] << 4) | r[0]]
    INV_VIRT, INV_SUPER, INV_DIRECT = 0x6E, 0x6F, 0x70
    def const4(a, v): return [((v & 0xF) << 12) | (a << 8) | 0x12]
    def const16(a, v): return [(a << 8) | 0x13, v & 0xFFFF]
    def const32(a, v): return [(a << 8) | 0x14, v & 0xFFFF, (v >> 16) & 0xFFFF]   # const vAA, #+BBBBBBBB
    def new_inst(a, t): return [(a << 8) | 0x22, t]
    def move_res_obj(a): return [(a << 8) | 0x0C]
    def const_str(a, s): return [(a << 8) | 0x1A, s]
    def move_res(a): return [(a << 8) | 0x0A]
    def ret(a): return [(a << 8) | 0x0F]
    def if_eqz(a, rel): return [(a << 8) | 0x38, rel & 0xFFFF]                 # rel: bu komutun başından, kod birimi
    def inv_super_range(first, count, idx): return [(count << 8) | 0x75, idx, first]
    INV_STATIC = 0x71
    RET_VOID = [0x000E]

    # onCreate: v0=WebView v1=geçici v2=sabit v3=geçici  p0=v4(this) p1=v5(bundle)
    THIS, B = 4, 5
    oncreate = []
    oncreate += i35c(INV_SUPER, [THIS, B], M('Activity', 'onCreate'))
    oncreate += const4(2, 1)                                             # FEATURE_NO_TITLE
    oncreate += i35c(INV_VIRT, [THIS, 2], M('Activity', 'requestWindowFeature'))
    oncreate += i35c(INV_VIRT, [THIS], M('Activity', 'getWindow'))
    oncreate += move_res_obj(1)
    oncreate += const16(2, 0x80)                                         # FLAG_KEEP_SCREEN_ON
    oncreate += i35c(INV_VIRT, [1, 2], M('Window', 'addFlags'))
    oncreate += const32(2, 0xFF0F1216)                                   # koyu renk (#0F1216)
    oncreate += i35c(INV_VIRT, [1, 2], M('Window', 'setStatusBarColor'))
    oncreate += new_inst(0, Ty('WV'))
    oncreate += i35c(INV_DIRECT, [0, THIS], M('WV', '<init>'))
    oncreate += i35c(INV_VIRT, [0, 2], M('WV', 'setBackgroundColor'))
    oncreate += i35c(INV_VIRT, [0], M('WV', 'getSettings'))
    oncreate += move_res_obj(1)
    oncreate += const4(2, 1)
    oncreate += i35c(INV_VIRT, [1, 2], M('WS', 'setJavaScriptEnabled'))
    oncreate += i35c(INV_VIRT, [1, 2], M('WS', 'setDomStorageEnabled'))
    # Uygulama içindeki sayfa (file://) yerel ağdaki LHM'ye kısıtlamasız bağlanabilsin
    oncreate += i35c(INV_VIRT, [1, 2], M('WS', 'setAllowFileAccess'))
    oncreate += i35c(INV_VIRT, [1, 2], M('WS', 'setAllowFileAccessFromFileURLs'))
    oncreate += i35c(INV_VIRT, [1, 2], M('WS', 'setAllowUniversalAccessFromFileURLs'))
    oncreate += const4(2, 0)                                             # MIXED_CONTENT_ALWAYS_ALLOW
    oncreate += i35c(INV_VIRT, [1, 2], M('WS', 'setMixedContentMode'))
    # userAgent += " LHMPanelApp"  (sayfa uygulama içinde olduğunu anlasın)
    oncreate += i35c(INV_VIRT, [1], M('WS', 'getUserAgentString'))
    oncreate += move_res_obj(3)
    oncreate += const_str(2, S(' LHMPanelApp'))
    oncreate += i35c(INV_VIRT, [3, 2], M('String', 'concat'))
    oncreate += move_res_obj(3)
    oncreate += i35c(INV_VIRT, [1, 3], M('WS', 'setUserAgentString'))
    oncreate += new_inst(1, Ty('Chrome'))
    oncreate += i35c(INV_DIRECT, [1], M('Chrome', '<init>'))
    oncreate += i35c(INV_VIRT, [0, 1], M('WV', 'setWebChromeClient'))
    oncreate += i35c(INV_VIRT, [THIS, 0], M('Activity', 'setContentView'))
    oncreate += const_str(1, S(START_URL))
    oncreate += i35c(INV_VIRT, [0, 1], M('WV', 'loadUrl'))
    oncreate += RET_VOID

    init = i35c(INV_DIRECT, [0], M('Activity', '<init>')) + RET_VOID

    # Chrome (WebChromeClient alt sınıfı)
    chrome_init = i35c(INV_DIRECT, [0], M('WCC', '<init>')) + RET_VOID
    # onJsPrompt: v0,v1 yerel  p0=v2(this) view=v3 url=v4 message=v5 default=v6 result=v7
    #   if (message.startsWith("lhm:ui:")) { view.setSystemUiVisibility(Integer.parseInt(message.substring(7)));
    #                                        result.confirm(); return true; }
    #   return super.onJsPrompt(view, url, message, default, result);
    jp = []
    jp += const_str(0, S(UI_PREFIX))
    jp += i35c(INV_VIRT, [5, 0], M('String', 'startsWith'))
    jp += move_res(0)
    at_if = len(jp); jp += if_eqz(0, 0)                                  # hedef aşağıda yazılır
    jp += const4(0, len(UI_PREFIX))
    jp += i35c(INV_VIRT, [5, 0], M('String', 'substring'))
    jp += move_res_obj(0)
    jp += i35c(INV_STATIC, [0], M('Integer', 'parseInt'))
    jp += move_res(0)
    jp += i35c(INV_VIRT, [3, 0], M('View', 'setSystemUiVisibility'))
    jp += i35c(INV_VIRT, [7], M('JPR', 'confirm'))
    jp += const4(0, 1)
    jp += ret(0)
    jp[at_if + 1] = (len(jp) - at_if) & 0xFFFF
    jp += inv_super_range(2, 6, M('WCC', 'onJsPrompt'))
    jp += move_res(0)
    jp += ret(0)

    def code_item(regs, ins, outs, insns):
        b = struct.pack('<HHHHII', regs, ins, outs, 0, 0, len(insns))
        b += b''.join(struct.pack('<H', x) for x in insns)
        return b

    # --- yerleşim ----------------------------------------------------------
    HDR = 0x70
    off = HDR
    string_ids_off = off; off += 4 * len(strings)
    type_ids_off = off; off += 4 * len(types)
    proto_ids_off = off; off += 12 * len(protos)
    method_ids_off = off; off += 8 * len(meths)
    class_defs_off = off; off += 32 * 2
    data_off = off

    data = bytearray()
    def here(): return data_off + len(data)

    # type_list'ler
    tl_off = {}
    for p in protos:
        ps = p[1]
        if ps and ps not in tl_off:
            align(data)
            tl_off[ps] = here()
            data += struct.pack('<I', len(ps)) + b''.join(struct.pack('<H', Ty(x)) for x in ps)
    type_list_count = len(tl_off)
    type_list_start = min(tl_off.values())

    # code_item'lar
    align(data)
    code_start = here()
    init_off = here(); data += code_item(1, 1, 1, init); align(data)
    oncreate_off = here(); data += code_item(6, 2, 2, oncreate); align(data)
    chrome_init_off = here(); data += code_item(1, 1, 1, chrome_init); align(data)
    jp_off = here(); data += code_item(8, 6, 6, jp); align(data)

    # string_data
    string_data_start = here()
    sdata_off = []
    for s in strings:
        sdata_off.append(here())
        data += uleb(len(s.encode('utf-16-le')) // 2) + mutf8(s) + b'\x00'

    # class_data
    class_data_off = here()
    data += uleb(0) + uleb(0) + uleb(1) + uleb(1)
    data += uleb(M('Main', '<init>')) + uleb(0x10001) + uleb(init_off)
    data += uleb(M('Main', 'onCreate')) + uleb(0x0004) + uleb(oncreate_off)
    chrome_data_off = here()
    data += uleb(0) + uleb(0) + uleb(1) + uleb(1)
    data += uleb(M('Chrome', '<init>')) + uleb(0x10001) + uleb(chrome_init_off)
    data += uleb(M('Chrome', 'onJsPrompt')) + uleb(0x0001) + uleb(jp_off)

    # map_list
    align(data)
    map_off = here()
    items = [
        (0x0000, 1, 0),
        (0x0001, len(strings), string_ids_off),
        (0x0002, len(types), type_ids_off),
        (0x0003, len(protos), proto_ids_off),
        (0x0005, len(meths), method_ids_off),
        (0x0006, 2, class_defs_off),
        (0x1001, type_list_count, type_list_start),
        (0x2001, 4, code_start),
        (0x2002, len(strings), string_data_start),
        (0x2000, 2, class_data_off),
        (0x1000, 1, map_off),
    ]
    data += struct.pack('<I', len(items))
    for t, n, o in items:
        data += struct.pack('<HHII', t, 0, n, o)
    align(data)

    # --- tablolar ------------------------------------------------------------
    tbl = bytearray()
    for o in sdata_off: tbl += struct.pack('<I', o)
    for d in types: tbl += struct.pack('<I', sidx[d])
    for p in protos:
        tbl += struct.pack('<III', S(shorty_of(p[0], list(p[1]))), Ty(p[0]), tl_off.get(p[1], 0))
    for m in meths:
        tbl += struct.pack('<HHI', Ty(m[0]), pidx[(m[2], tuple(m[3]))], S(m[1]))
    tbl += struct.pack('<IIIIIIII', Ty('Main'), 0x0001, Ty('Activity'), 0, 0xFFFFFFFF, 0, class_data_off, 0)
    tbl += struct.pack('<IIIIIIII', Ty('Chrome'), 0x0001, Ty('WCC'), 0, 0xFFFFFFFF, 0, chrome_data_off, 0)
    assert HDR + len(tbl) == data_off

    file_size = data_off + len(data)
    hdr = bytearray(b'dex\n035\x00') + bytes(4) + bytes(20)
    hdr += struct.pack('<IIIIII', file_size, HDR, 0x12345678, 0, 0, map_off)
    hdr += struct.pack('<II', len(strings), string_ids_off)
    hdr += struct.pack('<II', len(types), type_ids_off)
    hdr += struct.pack('<II', len(protos), proto_ids_off)
    hdr += struct.pack('<II', 0, 0)                       # field_ids
    hdr += struct.pack('<II', len(meths), method_ids_off)
    hdr += struct.pack('<II', 2, class_defs_off)
    hdr += struct.pack('<II', len(data), data_off)
    assert len(hdr) == HDR
    dex = bytearray(hdr + tbl + data)
    dex[12:32] = hashlib.sha1(dex[32:]).digest()
    dex[8:12] = struct.pack('<I', zlib.adler32(bytes(dex[12:])) & 0xFFFFFFFF)
    return bytes(dex), dict(strings=strings, types=types, protos=protos, meths=meths, oncreate=oncreate)

# --------------------------------------------------------------------------
# Binary XML (AndroidManifest)
ANDROID_NS = "http://schemas.android.com/apk/res/android"
ATTR = {  # android.R.attr
    'label': 0x01010001, 'icon': 0x01010002, 'name': 0x01010003, 'exported': 0x01010010,
    'configChanges': 0x0101001f, 'minSdkVersion': 0x0101020c, 'versionCode': 0x0101021b,
    'versionName': 0x0101021c, 'targetSdkVersion': 0x01010270, 'usesCleartextTraffic': 0x010104ec,
}
T_REF, T_STR, T_DEC, T_HEX, T_BOOL = 0x01, 0x03, 0x10, 0x11, 0x12

def build_axml(tree, icon_res):
    # tree: (tag, [(ns?, name, type, value)], [children])
    res_names = sorted({a[1] for _, attrs, _ in walk(tree) for a in attrs if a[0]}, key=lambda n: ATTR[n])
    pool = list(res_names)
    def sid(s):
        if s not in pool: pool.append(s)
        return pool.index(s)
    sid('android'); sid(ANDROID_NS)
    for tag, attrs, _ in walk(tree):
        sid(tag)
        for ns, n, t, v in attrs:
            sid(n)
            if t == T_STR: sid(v)

    body = bytearray()
    def node(typ, ext):
        return struct.pack('<HHIIi', typ, 16, 16 + len(ext), 1, -1) + ext
    body += node(0x0100, struct.pack('<II', sid('android'), sid(ANDROID_NS)))
    def emit(el):
        tag, attrs, kids = el
        attrs = sorted(attrs, key=lambda a: (0, ATTR[a[1]]) if a[0] else (1, a[1]))
        ab = bytearray()
        for ns, n, t, v in attrs:
            nsi = sid(ANDROID_NS) if ns else 0xFFFFFFFF
            if t == T_STR: raw, data = sid(v), sid(v)
            elif t == T_BOOL: raw, data = 0xFFFFFFFF, (0xFFFFFFFF if v else 0)
            else: raw, data = 0xFFFFFFFF, v
            ab += struct.pack('<IIIHBBI', nsi, sid(n), raw, 8, 0, t, data)
        ext = struct.pack('<iIHHHHHH', -1, sid(tag), 20, 20, len(attrs), 0, 0, 0) + ab
        nonlocal body
        body += node(0x0102, ext)
        for k in kids: emit(k)
        body += node(0x0103, struct.pack('<iI', -1, sid(tag)))
    emit(tree)
    body += node(0x0101, struct.pack('<II', sid('android'), sid(ANDROID_NS)))

    sp = string_pool(pool, utf8=False)
    rmap = struct.pack('<HHI', 0x0180, 8, 8 + 4 * len(res_names)) + b''.join(struct.pack('<I', ATTR[n]) for n in res_names)
    total = 8 + len(sp) + len(rmap) + len(body)
    return struct.pack('<HHI', 0x0003, 8, total) + sp + rmap + bytes(body)

def walk(el):
    yield el
    for k in el[2]: yield from walk(k)

def string_pool(strs, utf8):
    offs, blob = [], bytearray()
    for s in strs:
        offs.append(len(blob))
        if utf8:
            b = s.encode('utf-8'); assert len(s) < 128 and len(b) < 128
            blob += bytes([len(s), len(b)]) + b + b'\x00'
        else:
            u = s.encode('utf-16-le'); assert len(u) // 2 < 0x8000
            blob += struct.pack('<H', len(u) // 2) + u + b'\x00\x00'
    align(blob)
    start = 28 + 4 * len(strs)
    size = start + len(blob)
    hdr = struct.pack('<HHIIIIII', 0x0001, 28, size, len(strs), 0, 0x100 if utf8 else 0, start, 0)
    return hdr + b''.join(struct.pack('<I', o) for o in offs) + bytes(blob)

# --------------------------------------------------------------------------
# resources.arsc  (0x7f010000 = drawable/icon -> res/drawable/icon.png)
def build_arsc(icon_path):
    gpool = string_pool([icon_path], utf8=True)
    tpool = string_pool(['drawable'], utf8=True)
    kpool = string_pool(['icon'], utf8=True)
    spec = struct.pack('<HHIBBHI', 0x0202, 16, 16 + 4, 1, 0, 0, 1) + struct.pack('<I', 0)
    config = struct.pack('<I', 64) + bytes(60)
    hsize = 20 + len(config)
    entries = struct.pack('<HHI', 8, 0, 0) + struct.pack('<HBBI', 8, 0, 0x03, 0)
    entries_start = hsize + 4
    typ = struct.pack('<HHIBBHII', 0x0201, hsize, entries_start + len(entries), 1, 0, 0, 1, entries_start) + config
    typ += struct.pack('<I', 0) + entries
    name = PKG.encode('utf-16-le').ljust(256, b'\x00')
    phdr = 288
    type_strings = phdr
    key_strings = phdr + len(tpool)
    psize = phdr + len(tpool) + len(kpool) + len(spec) + len(typ)
    pkg = struct.pack('<HHII', 0x0200, phdr, psize, 0x7f) + name + struct.pack('<IIIII', type_strings, 1, key_strings, 1, 0)
    assert len(pkg) == phdr
    pkg += tpool + kpool + spec + typ
    total = 12 + len(gpool) + len(pkg)
    return struct.pack('<HHII', 0x0002, 12, total, 1) + gpool + pkg

# --------------------------------------------------------------------------
def main(html_path, icon_png, out_apk, version_code=1, version_name="1.0"):
    dex, info = build_dex()
    icon_res = 0x7f010000
    A = lambda n, t, v: (True, n, t, v)
    manifest = ('manifest', [A('versionCode', T_DEC, version_code), A('versionName', T_STR, version_name), (False, 'package', T_STR, PKG)], [
        ('uses-sdk', [A('minSdkVersion', T_DEC, 24), A('targetSdkVersion', T_DEC, 29)], []),
        ('uses-permission', [A('name', T_STR, 'android.permission.INTERNET')], []),
        ('uses-permission', [A('name', T_STR, 'android.permission.VIBRATE')], []),   # sıcaklık alarmı
        ('application', [A('label', T_STR, 'LHM Panel'), A('icon', T_REF, icon_res), A('usesCleartextTraffic', T_BOOL, True)], [
            ('activity', [A('name', T_STR, PKG + '.MainActivity'), A('exported', T_BOOL, True),
                          A('configChanges', T_HEX, 0x0DB0), A('label', T_STR, 'LHM Panel')], [
                ('intent-filter', [], [
                    ('action', [A('name', T_STR, 'android.intent.action.MAIN')], []),
                    ('category', [A('name', T_STR, 'android.intent.category.LAUNCHER')], []),
                ]),
            ]),
        ]),
    ])
    axml = build_axml(manifest, icon_res)
    arsc = build_arsc('res/drawable/icon.png')
    with zipfile.ZipFile(out_apk, 'w') as z:
        z.writestr(zipfile.ZipInfo('AndroidManifest.xml'), axml, zipfile.ZIP_DEFLATED)
        z.writestr(zipfile.ZipInfo('classes.dex'), dex, zipfile.ZIP_DEFLATED)
        z.writestr(zipfile.ZipInfo('resources.arsc'), arsc, zipfile.ZIP_STORED)
        z.write(icon_png, 'res/drawable/icon.png', zipfile.ZIP_STORED)
        z.write(html_path, 'assets/index.html', zipfile.ZIP_DEFLATED)
    open(out_apk + '.dex', 'wb').write(dex)
    open(out_apk + '.axml', 'wb').write(axml)
    open(out_apk + '.arsc', 'wb').write(arsc)
    return info

if __name__ == '__main__':
    main(*sys.argv[1:4])
