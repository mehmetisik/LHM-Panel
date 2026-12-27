#!/usr/bin/env python3
"""Üretilen dex / binary XML / arsc dosyalarını bağımsız olarak çözüp doğrular."""
import hashlib, struct, sys, zlib

def u16(b, o): return struct.unpack_from('<H', b, o)[0]
def u32(b, o): return struct.unpack_from('<I', b, o)[0]
def uleb(b, o):
    r = s = 0
    while True:
        x = b[o]; o += 1; r |= (x & 0x7F) << s; s += 7
        if not x & 0x80: return r, o

errors = []
def check(c, msg):
    if not c: errors.append(msg)

# ---------------------------------------------------------------- DEX
def verify_dex(d):
    check(d[:8] == b'dex\n035\x00', 'magic')
    check(u32(d, 8) == zlib.adler32(d[12:]) & 0xFFFFFFFF, 'adler32')
    check(d[12:32] == hashlib.sha1(d[32:]).digest(), 'sha1')
    check(u32(d, 32) == len(d), 'file_size')
    check(u32(d, 36) == 0x70 and u32(d, 40) == 0x12345678, 'header_size/endian')
    (ss, so, ts, to, ps, po, fs, fo, ms, mo, cs, co, ds, do) = struct.unpack_from('<14I', d, 56)
    map_off = u32(d, 52)
    check(do + ds == len(d) and ds % 4 == 0, 'data range')
    def sdata(i):
        off = u32(d, so + 4 * i); n, o = uleb(d, off)
        e = d.index(b'\x00', o); s = d[o:e].decode('utf-8'); check(len(s) == n, f'utf16 len {s}'); return s
    strs = [sdata(i) for i in range(ss)]
    check(strs == sorted(strs), 'strings sorted')
    check(len(set(strs)) == len(strs), 'strings unique')
    types = [strs[u32(d, to + 4 * i)] for i in range(ts)]
    tids = [u32(d, to + 4 * i) for i in range(ts)]
    check(tids == sorted(tids) and len(set(tids)) == len(tids), 'types sorted')
    def tlist(off):
        if not off: return []
        check(off % 4 == 0, 'type_list align')
        n = u32(d, off); return [u16(d, off + 4 + 2 * k) for k in range(n)]
    protos = []
    for i in range(ps):
        sh, rt, pl = struct.unpack_from('<III', d, po + 12 * i)
        params = tlist(pl)
        short = ''.join('L' if types[t][0] in 'L[' else types[t] for t in [rt] + params)
        check(strs[sh] == short, f'shorty {strs[sh]} != {short}')
        protos.append((rt, params))
    check(protos == sorted(protos), 'protos sorted')
    meths = []
    for i in range(ms):
        c, p, n = struct.unpack_from('<HHI', d, mo + 8 * i)
        meths.append((c, n, p))
    check(meths == sorted(meths) and len(set(meths)) == len(meths), 'methods sorted')
    def mname(i):
        c, n, p = meths[i]; rt, pr = protos[p]
        return f"{types[c]}->{strs[n]}({''.join(types[t] for t in pr)}){types[rt]}"
    # class defs
    for ci in range(cs):
        cls, acc, sup, itf, src, ann, cdo, sv = struct.unpack_from('<8I', d, co + 32 * ci)
        print('class', types[cls], 'extends', types[sup], 'access', hex(acc))
        o = cdo
        sf, o = uleb(d, o); inf, o = uleb(d, o); dm, o = uleb(d, o); vm, o = uleb(d, o)
        check(sf == 0 and inf == 0, 'no fields')
        for kind, cnt in (('direct', dm), ('virtual', vm)):
            idx = 0
            for _ in range(cnt):
                diff, o = uleb(d, o); af, o = uleb(d, o); code, o = uleb(d, o); idx += diff
                check(meths[idx][0] == cls, f'method {mname(idx)} not in class')
                print(f'  {kind} {mname(idx)} flags={hex(af)}')
                disasm(d, code, strs, types, mname, protos, meths)
    # map
    n = u32(d, map_off); prev = -1
    for k in range(n):
        t, _, cnt, off = struct.unpack_from('<HHII', d, map_off + 4 + 12 * k)
        check(off > prev, f'map order {hex(t)}'); prev = off
    print('dex ok' if not errors else errors)

FORMATS = {0x0E: ('return-void', '10x'), 0x0C: ('move-result-object', '11x'), 0x12: ('const/4', '11n'),
           0x13: ('const/16', '21s'), 0x14: ('const', '31i'), 0x1A: ('const-string', '21c_s'),
           0x22: ('new-instance', '21c_t'), 0x6E: ('invoke-virtual', '35c'), 0x6F: ('invoke-super', '35c'),
           0x70: ('invoke-direct', '35c'), 0x71: ('invoke-static', '35c'), 0x75: ('invoke-super/range', '3rc'),
           0x0A: ('move-result', '11x'), 0x0F: ('return', '11x'), 0x38: ('if-eqz', '21t')}
def disasm(d, off, strs, types, mname, protos, meths):
    check(off % 4 == 0, 'code align')
    regs, ins, outs, tries, dbg, n = struct.unpack_from('<HHHHII', d, off)
    print(f'    regs={regs} ins={ins} outs={outs} units={n}')
    code = [u16(d, off + 16 + 2 * i) for i in range(n)]
    i = 0; maxreg = 0; maxargs = 0; starts = set(); targets = []
    def argc(m, static):   # çağrının beklediği kayıt sayısı (this + parametreler; long/double yok)
        return len(protos[meths[m][2]][1]) + (0 if static else 1)
    while i < n:
        starts.add(i)
        w = code[i]; op = w & 0xFF
        name, f = FORMATS.get(op, (None, None))
        check(name, f'unknown op {hex(op)} at {i}')
        if not name: return
        if f == '10x': txt = ''; ln = 1
        elif f == '11x': a = w >> 8; txt = f'v{a}'; ln = 1; maxreg = max(maxreg, a)
        elif f == '11n': a = (w >> 8) & 0xF; b = w >> 12; txt = f'v{a}, #{b}'; ln = 1; maxreg = max(maxreg, a)
        elif f == '21s': a = w >> 8; txt = f'v{a}, #{hex(code[i+1])}'; ln = 2; maxreg = max(maxreg, a)
        elif f == '31i': a = w >> 8; txt = f'v{a}, #{hex(code[i+1] | code[i+2] << 16)}'; ln = 3; maxreg = max(maxreg, a)
        elif f == '21c_s': a = w >> 8; txt = f'v{a}, "{strs[code[i+1]]}"'; ln = 2; maxreg = max(maxreg, a)
        elif f == '21c_t': a = w >> 8; txt = f'v{a}, {types[code[i+1]]}'; ln = 2; maxreg = max(maxreg, a)
        elif f == '35c':
            cnt = w >> 12; g = (w >> 8) & 0xF; r = code[i+2]
            rr = [r & 0xF, (r >> 4) & 0xF, (r >> 8) & 0xF, (r >> 12) & 0xF, g][:cnt]
            maxreg = max([maxreg] + rr); maxargs = max(maxargs, cnt)
            txt = '{' + ', '.join(f'v{x}' for x in rr) + '}, ' + mname(code[i+1]); ln = 3
            check(cnt == argc(code[i+1], op == 0x71), f'arg count at {i}')
        elif f == '3rc':
            cnt = w >> 8; first = code[i+2]
            maxreg = max(maxreg, first + cnt - 1); maxargs = max(maxargs, cnt)
            txt = f'{{v{first} .. v{first + cnt - 1}}}, ' + mname(code[i+1]); ln = 3
            check(cnt == argc(code[i+1], False), f'arg count at {i}')
        elif f == '21t':
            a = w >> 8; rel = code[i+1] - (0x10000 if code[i+1] & 0x8000 else 0)
            targets.append(i + rel); txt = f'v{a}, {i + rel:04x}'; ln = 2; maxreg = max(maxreg, a)
        print(f'      {i:04x}: {name} {txt}')
        i += ln
    check(i == n, 'insn length')
    check(all(t in starts for t in targets), 'branch target')
    check(code and (code[-1] & 0xFF) in (0x0E, 0x0F), 'ends with return')
    check(ins <= regs, 'ins <= regs')
    check(maxreg < regs, 'register range')
    check(maxargs <= outs, f'outs {maxargs} > {outs}')

# ---------------------------------------------------------------- string pool
def pool(b, o):
    typ, hs, size, cnt, sty, flags, ss, _ = struct.unpack_from('<HHIIIIII', b, o)
    check(typ == 1 and hs == 28, 'pool header')
    out = []
    for i in range(cnt):
        so = o + ss + u32(b, o + 28 + 4 * i)
        if flags & 0x100:
            cl, bl = b[so], b[so + 1]; s = b[so + 2: so + 2 + bl].decode(); check(b[so + 2 + bl] == 0, 'utf8 nul')
        else:
            n = u16(b, so); s = b[so + 2: so + 2 + 2 * n].decode('utf-16-le'); check(u16(b, so + 2 + 2 * n) == 0, 'utf16 nul')
        out.append(s)
    check(size % 4 == 0, 'pool size align')
    return out, size

# ---------------------------------------------------------------- AXML
def verify_axml(b):
    check(u16(b, 0) == 3 and u32(b, 4) == len(b), 'xml header')
    strs, sz = pool(b, 8); o = 8 + sz
    check(u16(b, o) == 0x180, 'resmap'); rsz = u32(b, o + 4)
    rids = [u32(b, o + 8 + 4 * i) for i in range((rsz - 8) // 4)]; o += rsz
    depth = 0; lines = []
    ns_uri = None
    while o < len(b):
        typ, hs, size = struct.unpack_from('<HHI', b, o)
        check(hs == 16, 'node header')
        if typ == 0x100: ns_uri = strs[u32(b, o + 20)]
        elif typ == 0x102:
            ns, name, ast, asz, cnt = struct.unpack_from('<iIHHH', b, o + 16)
            check(ast == 20 and asz == 20, 'attr ext')
            attrs = []
            prev = -1
            for k in range(cnt):
                a = o + 16 + 20 + 20 * k
                ans, an, raw, vs, _, vt, vd = struct.unpack_from('<IIIHBBI', b, a)
                rid = rids[an] if an < len(rids) else None
                if rid is not None: check(rid > prev, 'attrs sorted by id'); prev = rid
                check(vs == 8, 'value size')
                check((ans != 0xFFFFFFFF) == (rid is not None), f'ns/resid mismatch {strs[an]}')
                pre = 'android:' if ans != 0xFFFFFFFF else ''
                val = {0x03: lambda: strs[vd], 0x10: lambda: str(vd), 0x11: lambda: hex(vd),
                       0x12: lambda: 'true' if vd else 'false', 0x01: lambda: '@' + hex(vd)}[vt]()
                attrs.append(f'{pre}{strs[an]}="{val}"' + (f' [{hex(rid)}]' if rid else ''))
            lines.append('  ' * depth + f'<{strs[name]} ' + ' '.join(attrs) + '>'); depth += 1
        elif typ == 0x103: depth -= 1
        o += size
    check(depth == 0 and o == len(b), 'xml structure')
    check(ns_uri == 'http://schemas.android.com/apk/res/android', 'namespace')
    print('\n'.join(lines))

# ---------------------------------------------------------------- ARSC
def verify_arsc(b):
    check(u16(b, 0) == 2 and u32(b, 4) == len(b) and u32(b, 8) == 1, 'table header')
    gs, gsz = pool(b, 12); o = 12 + gsz
    typ, hs, size, pid = struct.unpack_from('<HHII', b, o)
    check(typ == 0x200 and hs == 288 and o + size == len(b), 'package')
    name = b[o + 12:o + 268].decode('utf-16-le').rstrip('\x00')
    tso, _, kso, _, _ = struct.unpack_from('<5I', b, o + 268)
    tstr, _ = pool(b, o + tso); kstr, _ = pool(b, o + kso)
    p = o + 288 + pool(b, o + tso)[1] + pool(b, o + kso)[1]
    while p < o + size:
        t, h, sz = struct.unpack_from('<HHI', b, p)
        if t == 0x201:
            tid, = struct.unpack_from('<B', b, p + 8); cnt, est = struct.unpack_from('<II', b, p + 12)
            for e in range(cnt):
                eo = u32(b, p + h + 4 * e); ea = p + est + eo
                esz, ef, key = struct.unpack_from('<HHI', b, ea)
                vsz, _, vt, vd = struct.unpack_from('<HBBI', b, ea + esz)
                rid = (pid << 24) | (tid << 16) | e
                print(f'resource {hex(rid)} {name}:{tstr[tid-1]}/{kstr[key]} -> {gs[vd] if vt == 3 else vd}')
        p += sz
    check(p == o + size, 'chunks end')

if __name__ == '__main__':
    base = sys.argv[1]
    verify_dex(open(base + '.dex', 'rb').read())
    verify_axml(open(base + '.axml', 'rb').read())
    verify_arsc(open(base + '.arsc', 'rb').read())
    print('TÜMÜ GEÇTİ' if not errors else 'HATALAR: ' + str(errors))
