# 迁移 Python 安装的数据

Python 安装使用 `.runtime/` 保存订阅、设置、认证、脚本和进程记录。该目录可导入到独立的 ClashTerminalX 实例。

1. 使用原安装的命令停止原核心。
2. 选择尚未配置、没有运行核心的目标目录。
3. 导入运行目录：

   ```bash
   sudo clashtx --home /新实例的绝对路径 migrate --from /原安装的绝对路径/.runtime
   ```

4. 检查迁移提示后启动新实例：

   ```bash
   sudo clashtx --home /新实例的绝对路径 start
   ```

源目录保持不变，目标目录会创建迁移备份。订阅分配独立文件名，运行配置重新生成并校验。不导入进程 ID，也不接管其他实例的核心。

支持导入 `global_script.js`。`global_script.py` 仅备份、不执行；可将转换逻辑改写到 `global_script.js` 的 `main(config)` 中。域名/IP 直连配置可直接使用 `config/direct.txt`。

当前配置、网络和更新命令见 [README](../README-CN.md)。
