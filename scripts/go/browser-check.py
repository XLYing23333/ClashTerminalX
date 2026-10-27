#!/usr/bin/env python3
"""Real Chromium UI workflow, executed only in a disposable remote container."""
import json
import os
import pathlib
import subprocess
import sys
import time
from selenium import webdriver
from selenium.webdriver.chrome.service import Service
from selenium.webdriver.common.by import By
from selenium.webdriver.support.ui import WebDriverWait, Select
from selenium.webdriver.support import expected_conditions as EC

version=(pathlib.Path('/work/internal/app/VERSION').read_text().strip())
evidence=pathlib.Path('/work/build/evidence');evidence.mkdir(parents=True,exist_ok=True)
subprocess.run(['dpkg','-i',f'/work/dist/clashtx_{version}_amd64.deb'],check=True)
subprocess.run(['clashtx','start'],check=True)
fixture_dir=pathlib.Path('/tmp/browser-provider');fixture_dir.mkdir()
(fixture_dir/'sub.yaml').write_text('''proxies:
  - name: 浏览器节点
    type: http
    server: 127.0.0.1
    port: 29999
proxy-groups:
  - name: 浏览器组
    type: select
    proxies: [浏览器节点, DIRECT]
rules:
  - MATCH,DIRECT
''')
provider=subprocess.Popen([sys.executable,'-m','http.server','29998','--bind','127.0.0.1','--directory',str(fixture_dir)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
web=subprocess.Popen(['clashtx','ui'],stdout=open('/tmp/browser-web.log','w'),stderr=subprocess.STDOUT)
options=webdriver.ChromeOptions()
for flag in ['--headless=new','--no-sandbox','--disable-dev-shm-usage','--disable-gpu','--window-size=1440,1000','--no-proxy-server']:
    options.add_argument(flag)
options.set_capability('goog:loggingPrefs', {'browser':'ALL'})
options.binary_location='/usr/bin/chromium'
browser=webdriver.Chrome(service=Service('/usr/bin/chromedriver'), options=options)
wait=WebDriverWait(browser,30)
def click(identifier): wait.until(EC.element_to_be_clickable((By.ID,identifier))).click()
def page(tab): browser.find_element(By.CSS_SELECTOR,f'[data-tab="{tab}"]').click()
def toast(): wait.until(lambda d:'hidden' not in d.find_element(By.ID,'toast').get_attribute('class')); assert 'error' not in browser.find_element(By.ID,'toast').get_attribute('class'),browser.find_element(By.ID,'toast').text
try:
    time.sleep(1);browser.get('http://127.0.0.1:7887')
    wait.until(EC.visibility_of_element_located((By.ID,'login-screen')))
    browser.find_element(By.ID,'login-password').send_keys('7897');click('login-submit')
    wait.until(EC.visibility_of_element_located((By.ID,'authenticated-app')))
    wait.until(lambda d: d.find_element(By.ID,'dash-active').text in ['Running','运行中'])
    click('core-check')
    wait.until(lambda d: d.find_element(By.ID,'core-update-status').text and 'Checking' not in d.find_element(By.ID,'core-update-status').text)
    assert 'latest:' in browser.find_element(By.ID,'core-update-status').text,browser.find_element(By.ID,'core-update-status').text
    assert browser.find_element(By.ID,'core-update').get_attribute('disabled')
    click('lang-toggle');assert browser.find_element(By.ID,'page-title').text=='仪表盘'
    click('theme-toggle');browser.save_screenshot('/work/build/evidence/web-dashboard.png')
    page('subscriptions');browser.find_element(By.ID,'sub-name').send_keys('浏览器订阅');browser.find_element(By.ID,'sub-url').send_keys('http://127.0.0.1:29998/sub.yaml');click('sub-save')
    wait.until(lambda d: '浏览器订阅' in d.find_element(By.ID,'sub-table').text)
    browser.find_element(By.CSS_SELECTOR,'#sub-table tbody tr').click();click('sub-activate');toast()
    wait.until(lambda d: '🟢' in d.find_element(By.ID,'sub-table').text)
    click('sub-update');toast();click('sub-update-all');toast()
    page('nodes');click('nodes-refresh')
    wait.until(lambda d: '浏览器组' in d.find_element(By.ID,'group-list').text)
    groups=browser.find_elements(By.CSS_SELECTOR,'.group-item')
    next(g for g in groups if '浏览器组' in g.text).click()
    wait.until(lambda d:'浏览器节点' in d.find_element(By.ID,'node-table').text)
    browser.find_element(By.CSS_SELECTOR,'#node-table tbody tr').click();click('node-select');toast()
    Select(browser.find_element(By.ID,'sort-select')).select_by_value('a-z')
    Select(browser.find_element(By.ID,'mode-select')).select_by_value('global');toast()
    click('node-test-all');wait.until(lambda d: 'Starting' not in d.find_element(By.ID,'test-all-progress').text);time.sleep(4)
    browser.save_screenshot('/work/build/evidence/web-nodes.png')
    page('proxy');click('proxy-disable');toast();click('proxy-enable');toast();click('proxy-apply');toast()
    assert '7897' in browser.find_element(By.ID,'proxy-status-lines').text
    page('subscriptions')
    wait.until(lambda d:'浏览器订阅' in d.find_element(By.ID,'sub-table').text)
    browser.find_element(By.CSS_SELECTOR,'#sub-table tbody tr').click();click('sub-delete')
    wait.until(lambda d:'浏览器订阅' not in d.find_element(By.ID,'sub-table').text)
    click('logout-btn');wait.until(EC.visibility_of_element_located((By.ID,'login-screen')))
    errors=[x for x in browser.get_log('browser') if x['level']=='SEVERE' and '401' not in x['message'] and 'favicon' not in x['message']]
    assert not errors,errors
    pathlib.Path('/work/build/evidence/browser-results.json').write_text(json.dumps({'result':'pass','checks':['core-update-check','login','dashboard','language','theme','subscriptions','activation','refresh','nodes','selection','sort','mode','latency','proxy','logout']},indent=2)+'\n')
    print('PASS: real Chromium Web workflow')
finally:
    browser.quit();web.terminate();web.wait(timeout=10);provider.terminate();provider.wait(timeout=10)
    subprocess.run(['clashtx','stop'],check=True)
