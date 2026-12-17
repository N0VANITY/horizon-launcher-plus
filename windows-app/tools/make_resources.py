# Generuje ikonę .ico oraz resource_windows_amd64.syso (ikona + VERSIONINFO)
# dla horizon-launcher-plus.exe. Uruchamiać z katalogu windows-app:
#   python3 tools/make_resources.py
import io, os, struct
_version_file=os.path.join(os.path.dirname(os.path.abspath(__file__)),'..','..','VERSION')
VERSION=open(_version_file,encoding='utf-8').read().strip() if os.path.exists(_version_file) else '1.2.2'
FILE_VERSION=VERSION+'.0'
from PIL import Image, ImageDraw

def draw_icon(size):
    s=size*4
    img=Image.new('RGBA',(s,s),(0,0,0,0))
    d=ImageDraw.Draw(img)
    d.rounded_rectangle([s*0.04,s*0.04,s*0.96,s*0.96],radius=s*0.18,fill=(13,17,29,255),outline=(56,199,244,255),width=max(2,int(s*0.03)))
    # chunk grid bottom
    for i in range(4):
        for j in range(2):
            x0=s*(0.18+i*0.16); y0=s*(0.62+j*0.14)
            col=(56,199,244,255) if (i+j)%2 else (52,211,153,255)
            d.rounded_rectangle([x0,y0,x0+s*0.13,y0+s*0.11],radius=s*0.02,fill=col)
    # diamond / H horizon
    cx,cy=s*0.5,s*0.36
    d.polygon([(cx,cy-s*0.20),(cx+s*0.24,cy),(cx,cy+s*0.20),(cx-s*0.24,cy)],fill=(124,92,255,255))
    d.polygon([(cx,cy-s*0.11),(cx+s*0.13,cy),(cx,cy+s*0.11),(cx-s*0.13,cy)],fill=(235,235,240,255))
    return img.resize((size,size),Image.LANCZOS)

sizes=[16,24,32,48,64,128,256]
pngs=[]
for sz in sizes:
    buf=io.BytesIO(); draw_icon(sz).save(buf,'PNG'); pngs.append(buf.getvalue())
# ICO file
ico=struct.pack('<HHH',0,1,len(sizes))
off=6+16*len(sizes)
for sz,data in zip(sizes,pngs):
    ico+=struct.pack('<BBBBHHII',sz%256,sz%256,0,0,1,32,len(data),off); off+=len(data)
for data in pngs: ico+=data
os.makedirs('assets', exist_ok=True)
open('assets/horizon-launcher-plus.ico','wb').write(ico)

# group icon data
grp=struct.pack('<HHH',0,1,len(sizes))
for i,(sz,data) in enumerate(zip(sizes,pngs),start=1):
    grp+=struct.pack('<BBBBHHIH',sz%256,sz%256,0,0,1,32,len(data),i)

def pad4(b): return b+b'\x00'*((-len(b))%4)
def utf16(s): return s.encode('utf-16-le')+b'\x00\x00'
def vs_string(key,val):
    body=utf16(key)+pad4(b'')  # value aligned after key+null? compute below
    # structure: len, vallen, type, key, pad, value
    keyb=utf16(key); valb=utf16(val)
    header_len=6+len(keyb)
    pad=(-header_len)%4
    total=header_len+pad+len(valb)
    return struct.pack('<HHH',total,len(val)+1,1)+keyb+b'\x00'*pad+valb
def vs_block(key,children,value=b'',vtype=1,vallen=0):
    keyb=utf16(key)
    header_len=6+len(keyb)
    pad=(-header_len)%4
    body=b'\x00'*pad+value
    if value:
        body+=b'\x00'*((- (header_len+len(body)))%4)
    for c in children:
        body+=pad4(c) if False else c
        body+=b'\x00'*((-(header_len+len(body)))%4) if c is not children[-1] else b''
    total=header_len+len(body)
    return struct.pack('<HHH',total,vallen,vtype)+keyb+body

strings=[('CompanyName','Horizon Launcher Plus (projekt nieoficjalny)'),
('FileDescription','Horizon Launcher Plus — polski launcher Horizona'),
('FileVersion',FILE_VERSION),('InternalName','horizon-launcher-plus'),
('LegalCopyright','Projekt nieoficjalny; niepowiazany z Mojang/Microsoft/Horizon'),
('OriginalFilename','horizon-launcher-plus.exe'),
('ProductName','Horizon Launcher Plus'),('ProductVersion',FILE_VERSION)]
# build manually with alignment relative to start (assume aligned)
def align(b):
    return b+b'\x00'*((-len(b))%4)
def make_string(k,v):
    keyb=utf16(k); valb=utf16(v)
    total=6+len(keyb); total+=(-total)%4; total+=len(valb)
    out=struct.pack('<HHH',total,len(v)+1,1)+keyb
    out=align(out)+valb
    assert len(out)==total
    return out
def make_table():
    children=b''
    for k,v in strings:
        children+=align(make_string(k,v)) if k!=strings[-1][0] else make_string(k,v)
    keyb=utf16('041504b0')  # Polish, unicode
    total=6+len(keyb); total+=(-total)%4; total+=len(children)
    out=struct.pack('<HHH',total,0,1)+keyb
    out=align(out)+children
    return out
def make_sfi():
    table=make_table(); keyb=utf16('StringFileInfo')
    total=6+len(keyb); total+=(-total)%4; total+=len(table)
    out=struct.pack('<HHH',total,0,1)+keyb
    return align(out)+table
def make_vfi():
    # Var: len, vallen=4, type=0, key Translation, pad, value lang+cp
    keyb=utf16('Translation'); val=struct.pack('<HH',0x0415,1200)
    total=6+len(keyb); total+=(-total)%4; total+=len(val)
    var=struct.pack('<HHH',total,4,0)+keyb; var=align(var)+val
    keyb=utf16('VarFileInfo')
    total=6+len(keyb); total+=(-total)%4; total+=len(var)
    out=struct.pack('<HHH',total,0,1)+keyb
    return align(out)+var
fixed=struct.pack('<13I',0xFEEF04BD,0x00010000,0x00010001,0,0x00010001,0,0x3f,0,0x40004,1,0,0,0)
# VS_FIXEDFILEINFO is 52 bytes = 13 DWORDs
sfi=make_sfi(); vfi=make_vfi()
children=align(sfi)+vfi
keyb=utf16('VS_VERSION_INFO')
total=6+len(keyb); total+=(-total)%4; total+=len(fixed); total+=(-total)%4; total+=len(children)
ver=struct.pack('<HHH',total,len(fixed),0)+keyb
ver=align(ver)+fixed; ver=align(ver)+children
assert len(ver)==total, (len(ver),total)

# resources: list (type,id,lang,data)
resources=[]
for i,data in enumerate(pngs,start=1): resources.append((3,i,0x0415,data))
resources.append((14,1,0x0415,grp))
resources.append((16,1,0x0415,ver))
# group by type then id
from collections import OrderedDict
types=OrderedDict()
for t,i,l,d in resources: types.setdefault(t,OrderedDict()).setdefault(i,[]).append((l,d))

# layout: root dir, type dirs, id dirs, data entries, blobs
# compute sizes
root_size=16+8*len(types)
type_dir_offsets={}; pos=root_size
for t,ids in types.items():
    type_dir_offsets[t]=pos; pos+=16+8*len(ids)
id_dir_offsets={}
for t,ids in types.items():
    for i,langs in ids.items():
        id_dir_offsets[(t,i)]=pos; pos+=16+8*len(langs)
data_entry_offsets={}
for t,i,l,d in resources:
    data_entry_offsets[(t,i,l)]=pos; pos+=16
blob_offsets={}
for t,i,l,d in resources:
    pos+=(-pos)%8
    blob_offsets[(t,i,l)]=pos; pos+=len(d)
section=bytearray(pos)
def put_dir(off,entries):
    # entries: list (name, target_offset, is_dir)
    struct.pack_into('<IIHHHH',section,off,0,0,0,0,0,len(entries))
    for idx,(name,target,is_dir) in enumerate(entries):
        struct.pack_into('<II',section,off+16+idx*8,name,target|(0x80000000 if is_dir else 0))
put_dir(0,[(t,type_dir_offsets[t],True) for t in types])
for t,ids in types.items():
    put_dir(type_dir_offsets[t],[(i,id_dir_offsets[(t,i)],True) for i in ids])
    for i,langs in ids.items():
        put_dir(id_dir_offsets[(t,i)],[(l,data_entry_offsets[(t,i,l)],False) for l,d in langs])
relocs=[]
for t,i,l,d in resources:
    de=data_entry_offsets[(t,i,l)]; bo=blob_offsets[(t,i,l)]
    struct.pack_into('<IIII',section,de,bo,len(d),0,0)
    section[bo:bo+len(d)]=d
    relocs.append(de)  # OffsetToData field

# COFF
num_reloc=len(relocs)
header_size=20+40
raw_ptr=header_size
reloc_ptr=raw_ptr+len(section)
sym_ptr=reloc_ptr+num_reloc*10
# symbols: section symbol + aux? try 1 symbol, no aux
coff=struct.pack('<HHIIIHH',0x8664,1,0,sym_ptr,1,0,0)
sect_name=b'.rsrc\x00\x00\x00'
sect=sect_name+struct.pack('<IIIIIIHHI',0,len(section),len(section),raw_ptr,reloc_ptr,0,num_reloc,0,0x40000040)
out=bytearray(coff+sect+bytes(section))
for r in relocs:
    out+=struct.pack('<IIH',r,0,0x0003)  # ADDR32NB, symbol 0
# symbol: name .rsrc, value 0, section 1, type 0, class 3 static, aux 0
out+=b'.rsrc\x00\x00\x00'+struct.pack('<IhHBB',0,1,0,3,0)
out+=struct.pack('<I',4)  # string table size
open('resource_windows_amd64.syso','wb').write(out)
print('ico',len(ico),'ver',len(ver),'section',len(section),'syso',len(out))
