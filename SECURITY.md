# 安全问题 / Security

请不要在 Issue 里公开安全问题。用下面任一种方式告诉我们：

- GitHub 上的 **Security → Report a vulnerability**；
- 发邮件到 **dev@honeymeta.com**，标题以 `SECURITY:` 开头。

请写明版本、部署方式、重现步骤和影响。我们在 3 个工作日内回复。修复只进最新版本。

Please do not report security problems in public issues. Use **Security → Report a vulnerability** on GitHub, or write to **dev@honeymeta.com** with a subject that starts with `SECURITY:`. Tell us the version, how it was deployed, the steps and the impact. We reply within 3 working days. Fixes go into the latest release.

## 使用时请注意 / Please note

- 在公网上使用时请打开 HTTPS 和加密的 MQTT。Use HTTPS and MQTT over TLS on public networks.
- 解析脚本和场景脚本限制了运行时间，没有限制内存。只把编写权限给信得过的人。Scripts are limited in time but not in memory; give the permission to write them only to people you trust.
- 认证方式为“不认证”的产品，任何能访问该端口的人都能冒充设备。Anyone who can reach the port can act as a device of a product without authentication.
