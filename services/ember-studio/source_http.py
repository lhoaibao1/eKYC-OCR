"""HTTPS download transport: public addresses, TLS verification and credential-safe redirects."""
import http.client
import ipaddress
import json
import socket
import ssl
import urllib.error
import urllib.parse
import urllib.request
from common import key

class SourceError(ValueError):
    def __init__(self,message,status=0):super().__init__(message);self.status=status

def public_addresses(host,port=443):
    try:addresses=socket.getaddrinfo(host,port,type=socket.SOCK_STREAM)
    except OSError:raise SourceError('Không phân giải được tên máy chủ nguồn tải.') from None
    if not addresses or any(not ipaddress.ip_address(a[4][0]).is_global for a in addresses):
        raise SourceError('Nguồn tải phải là địa chỉ HTTPS công khai.')
    return addresses

def validate_url(url):
    p=urllib.parse.urlsplit(str(url))
    try:port=p.port
    except ValueError:raise SourceError('Port nguồn tải chưa hợp lệ.') from None
    if p.scheme!='https' or not p.hostname or p.username or p.password or port not in (None,443):
        raise SourceError('Dùng link HTTPS công khai, không kèm tài khoản trong URL.')
    return p

class PublicHTTPS(http.client.HTTPSConnection):
    def connect(self):
        last=None
        for family,kind,proto,_,address in public_addresses(self.host,self.port):
            sock=socket.socket(family,kind,proto);sock.settimeout(self.timeout)
            try:
                sock.connect(address)
                self.sock=self._context.wrap_socket(sock,server_hostname=self.host)
                return
            except OSError as e:last=e;sock.close()
        raise last or OSError('Cannot connect')

class PublicHandler(urllib.request.HTTPSHandler):
    def https_open(self,req):
        validate_url(req.full_url)
        return self.do_open(PublicHTTPS,req,context=ssl.create_default_context())

class SafeRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,req,fp,code,msg,headers,newurl):
        validate_url(newurl)
        result=super().redirect_request(req,fp,code,msg,headers,newurl)
        if result:
            # Hub redirects use signed CDN URLs; tokens must never follow a cross-host redirect.
            if urllib.parse.urlsplit(req.full_url).hostname!=urllib.parse.urlsplit(newurl).hostname:
                result.remove_header('Authorization')
        return result

opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),PublicHandler(),SafeRedirect())

def open_source(url,method='GET',headers=None,timeout=35):
    p=validate_url(url)
    outgoing={'User-Agent':'EmberStudio/3.0',**(headers or {})}
    if p.hostname=='huggingface.co':
        token=key('huggingface')
        if token:outgoing['Authorization']='Bearer '+token
    request=urllib.request.Request(url,method=method,headers=outgoing)
    try:return opener.open(request,timeout=timeout)
    except urllib.error.HTTPError as e:
        status=e.code;e.close()
        hints={401:'Nguồn yêu cầu đăng nhập/token hợp lệ.',403:'Nguồn chưa cấp quyền tải. Với model gated, cần chấp nhận giấy phép và dùng token có quyền đọc.',404:'Không tìm thấy kho hoặc tệp; kiểm tra ID và tên tệp.',429:'Nguồn tải đang giới hạn lượt. Thử lại sau hoặc chọn nguồn khác.'}
        raise SourceError('HTTP '+str(status)+': '+hints.get(status,'Nguồn tải từ chối yêu cầu.'),status) from None
    except (urllib.error.URLError,TimeoutError,OSError) as e:
        raise SourceError('Kết nối nguồn tải bị ngắt hoặc quá thời gian; có thể thử tải tiếp.') from None

def source_json(url,optional=False):
    try:
        with open_source(url) as r:raw=r.read(16*1024*1024+1)
    except SourceError as e:
        if optional and e.status==404:return {}
        raise
    if len(raw)>16*1024*1024:raise SourceError('Metadata nguồn quá lớn; hãy chọn tệp cụ thể bằng URL trực tiếp.')
    try:return json.loads(raw)
    except (ValueError,UnicodeError):raise SourceError('Nguồn trả trang HTML hoặc dữ liệu chưa đúng JSON.') from None
