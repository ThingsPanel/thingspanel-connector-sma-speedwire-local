#!/usr/bin/env python3
from lab_api import *
import hashlib
admin,tenant=init()
installation=next(e['installation'] for e in api('GET','/api/v1/plugin/catalog',admin) if e['id']=='sma-speedwire-local')
assert installation['state']=='enabled'
plugin=api('GET','/api/v1/service/plugin/info',tenant,query={'service_identifier':'sma-speedwire-local'})
pid=plugin['id']
form=api('GET','/api/v1/service/access/voucher/form',tenant,query={'service_plugin_id':pid})
assert 'susy_id' in json.dumps(form)
state={}
for task,usage,susy,serial,expected,recovery in [
 ('SHM','grid',270,123456,{'power_w':-125,'power_import_w':125,'power_export_w':250,'energy_import_kwh':3.5,'energy_export_kwh':1,'current_l1_a':0,'voltage_l1_v':230.5},{'power_w':0,'power_import_w':0,'power_export_w':0,'energy_import_kwh':3.75,'energy_export_kwh':1.25,'current_l1_a':0,'voltage_l1_v':230.5}),
 ('EM','pv',349,654321,{'power_w':300,'power_import_w':200,'power_export_w':500,'energy_import_kwh':2,'energy_export_kwh':5,'current_l1_a':0,'voltage_l1_v':230.5},{'power_w':0,'power_import_w':0,'power_export_w':0,'energy_import_kwh':2.25,'energy_export_kwh':5.25,'current_l1_a':0,'voltage_l1_v':230.5})]:
    number='sma-'+hashlib.sha256(susy.to_bytes(2,'big')+serial.to_bytes(4,'big')).hexdigest()[:32]
    name='TP819-LAB-P046-'+task
    cfg={'source_ip':'172.31.219.240','susy_id':susy,'serial':serial,'usage':usage,'interval_seconds':5,'timeout_seconds':8}
    voucher=json.dumps(cfg)
    aid=api('POST','/api/v1/service/access',tenant,{'name':name,'service_plugin_id':pid,'voucher':voucher})['id']
    records=api('GET','/api/v1/service/access/device/list',tenant,query={'voucher':voucher,'page':1,'page_size':10})['list']
    assert len(records)==1
    d=records[0];pc=json.loads(d['protocol_config'])
    assert d['device_number']==number==pc['device_number'] and pc['remote_id']==number and not d.get('is_bind',False)
    template=api('POST','/api/v1/device/template',tenant,{'name':name,'description':'synthetic passive SMA meter test'})
    if isinstance(template,dict) and template.get('id'):
        tid=template['id']
    else:
        hits=[x for x in api('GET','/api/v1/device/template',tenant,query={'name':name,'page':1,'page_size':10})['list'] if x.get('name')==name]
        assert len(hits)==1
        tid=hits[0]['id']
    for k in expected:
        unit='kWh' if k.endswith('_kwh') else 'W' if k.endswith('_w') else 'V' if k.endswith('_v') else 'A'
        api('POST','/api/v1/device/model/telemetry',tenant,{'data_identifier':k,'data_name':k,'unit':unit,'data_type':'Number','read_write_flag':'R','description':'Synthetic fixture field','device_template_id':tid})
    cid=api('POST','/api/v1/device_config',tenant,{'name':name+'-config','device_type':'1','protocol_type':'MQTT','device_conn_type':'B','device_template_id':tid})['id']
    result=api('POST','/api/v1/device/service/access/batch',tenant,{'service_access_id':aid,'device_list':[{'device_name':name,'device_number':number,'device_config_id':cid,'protocol_config':d['protocol_config']}]})
    if isinstance(result,list) and len(result)==1:
        bound=result[0]
    else:
        hits=[r for r in api('GET','/api/v1/device/list',tenant,query={'name':name,'page':1,'page_size':10})['list'] if r.get('name')==name]
        assert len(hits)==1
        bound=hits[0]
    state[task]={'device_id':bound['id'],'device_number':number,'voucher':voucher,'expected':expected,'recovery':recovery}
    save_private('p046-bound-ids.json',state)
assert state['SHM']['device_id']!=state['EM']['device_id']
print('BIND COMPLETE')
