#!/usr/bin/env python3
from lab_api import *
admin,tenant=init()
catalog=api('GET','/api/v1/plugin/catalog',admin)
entries=[c for c in catalog if c.get('id')=='sma-speedwire-local']
assert len(entries)==1,'signed P046 catalog entry absent'
entry=entries[0]
print('Verified P046 listed from signed Agent catalog', {'id':entry.get('id'),'version':entry.get('version'),'service_identifier':entry.get('service_identifier')})
field=entry.get('fields',{}).get('SMA_SPEEDWIRE_ALLOWED_CIDRS')
assert entry.get('version')=='1.0.1' and isinstance(field,dict)
assert field.get('required') is True and field.get('secret') is False and not field.get('default')
assert field.get('pattern')
iface=entry.get('fields',{}).get('SMA_SPEEDWIRE_INTERFACE')
assert isinstance(iface,dict) and iface.get('required') is True and iface.get('secret') is False and not iface.get('default') and iface.get('pattern')
print('PASS catalog exposes required CIDR and multicast interface fields without default')
assert not entry.get('installation'),'fresh isolated run required'
row=api('POST','/api/v1/plugin/installs',admin,{'plugin_id':'sma-speedwire-local','config':{}},headers={'Idempotency-Key':'tp819-lab-p046-uid-v101'})
assert row.get('state')=='pending_config' and row.get('id') and row.get('generation',0)==0
assert not row.get('config',{}).get('SMA_SPEEDWIRE_ALLOWED_CIDRS') and not row.get('config',{}).get('SMA_SPEEDWIRE_INTERFACE')
print('PASS missing CIDR stays pending_config without starting plugin')
path='/api/v1/plugin/installs/'+row['id']+'/config'
for forbidden in ('0.0.0.0/0','::/0','0.0.0.0/00','not-cidr','172.31.219.240/32,0.0.0.0/0'):
    try:
        api('PUT',path,admin,{'config':{'SMA_SPEEDWIRE_ALLOWED_CIDRS':forbidden,'SMA_SPEEDWIRE_INTERFACE':'eth0'}})
    except RuntimeError as exc:
        assert 'HTTP 400' in str(exc) or 'returned code 400' in str(exc)
    else: raise AssertionError('invalid CIDR accepted')
    assert api('GET','/api/v1/plugin/installs/'+row['id'],admin).get('state')=='pending_config'
print('PASS invalid CIDR and IPv4/IPv6 /0 rejected by platform form')
try:
    api('PUT',path,admin,{'config':{'SMA_SPEEDWIRE_ALLOWED_CIDRS':'172.31.219.240/32','SMA_SPEEDWIRE_INTERFACE':'*'}})
except RuntimeError as exc:
    assert 'HTTP 400' in str(exc) or 'returned code 400' in str(exc)
else: raise AssertionError('invalid interface accepted')
assert api('GET','/api/v1/plugin/installs/'+row['id'],admin).get('state')=='pending_config'
print('PASS invalid interface rejected by platform form')
# Only the dedicated synthetic fixture IP, explicit operator input through
# the official API (not a catalog fixed/default CIDR).
row=api('PUT',path,admin,{'config':{'SMA_SPEEDWIRE_ALLOWED_CIDRS':'172.31.219.240/32','SMA_SPEEDWIRE_INTERFACE':'eth0'}})
assert row.get('state') in ('installing','enabled') and row.get('config',{}).get('SMA_SPEEDWIRE_ALLOWED_CIDRS')=='172.31.219.240/32'
assert row.get('config',{}).get('SMA_SPEEDWIRE_INTERFACE')=='eth0'
print('PASS explicit isolated fixture CIDR and multicast interface accepted via official config API')
assert row.get('id')
for i in range(60):
    row=api('GET','/api/v1/plugin/installs/'+row['id'],admin)
    view={k:row.get(k) for k in ('id','plugin_id','state','desired','health','version','generation','op_step','error_code')}
    print('P046 install',view,flush=True)
    if row.get('state')=='enabled' and row.get('health')=='ok':
        save_private('p046-install-evidence.json',view)
        break
    if row.get('state') in ('failed','disabled','error'):
        raise RuntimeError('P046 installation failed: '+str(view))
    time.sleep(5)
else: raise RuntimeError('P046 install deadline reached without enabled status')
