import re,sys
def wrap(path, a, b, props=None, allprops=False, skip=("id","group","menu","keys","kind","type","value","key")):
    L=open(path).read().split('\n')
    pat=re.compile(r'(\b[A-Za-z_][\w]*|"[^"]+"):(\s*)"((?:[^"\\]|\\.)*)"')
    def rep(m):
        k=m.group(1).strip('"')
        if props is not None and k not in props: return m.group(0)
        if props is None and k in skip: return m.group(0)
        return f'{m.group(1)}:{m.group(2)}N_("{m.group(3)}")'
    for i in range(a-1,b):
        L[i]=pat.sub(rep,L[i])
    s='\n'.join(L)
    open(path,'w').write(s)
def addimport(path, rel):
    s=open(path).read()
    m=re.search(r'import \{([^}]*)\} from "'+re.escape(rel)+'";',s)
    if m:
        names=[n.strip() for n in m.group(1).split(',') if n.strip()]
        if 'N_' not in names:
            names.append('N_'); names.sort(key=lambda x:x.lower())
            s=s.replace(m.group(0),'import { '+', '.join(names)+' } from "'+rel+'";')
    else:
        # insert after last import line
        lines=s.split('\n'); idx=0
        for i,l in enumerate(lines):
            if l.startswith('import ') or (l.startswith('} from ')): idx=i
        lines.insert(idx+1,'import { N_ } from "'+rel+'";')
        s='\n'.join(lines)
    open(path,'w').write(s)
