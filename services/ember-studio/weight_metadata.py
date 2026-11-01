import json
import math
import struct

def safetensors_parameters(stream):
    raw=stream.read(8)
    if len(raw)!=8:raise ValueError('Thiếu header Safetensors.')
    size=struct.unpack('<Q',raw)[0]
    if not 2<=size<=2*1024*1024:raise ValueError('Header Safetensors vượt kích thước hỗ trợ.')
    value=json.loads(stream.read(size));total=0
    for name,tensor in value.items():
        if name=='__metadata__':continue
        dims=tensor.get('shape')
        if not isinstance(dims,list) or any(not isinstance(d,int) or d<0 for d in dims):raise ValueError('Shape Safetensors chưa hợp lệ.')
        total+=math.prod(dims)
    return total
