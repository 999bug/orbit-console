import { CheckCircleTwoTone, CopyOutlined, SafetyCertificateOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { Alert, Button, Checkbox, Descriptions, Drawer, Form, Input, Select, Space, Tabs, Typography } from 'antd';
import { useCallback, useEffect, useState } from 'react';
import { api } from '@/lib/api';
import { copyText } from '@/lib/clipboard';
import { isWindowsPath } from '@/lib/format';
import { App } from 'antd';
import type { QuickAddInstallDraft } from '@/components/QuickAddHostModal';
import type { Host, InstallCommand, PermissionRepairInput, ProvisionInput, SSHCredential, SSHConnection, SSHTestResult } from '@/types';

interface SshInstallDrawerProps {
  host?: Host;
  draft?: QuickAddInstallDraft;
  onClose: () => void;
  onProvisioned?: () => void;
}

interface SSHFormValues extends SSHConnection {
  sudo_password: string;
  install_root: string;
}

function shellQuote(value: string): string {
  return "'" + value.replace(/'/g, "'\"'\"'") + "'";
}

function psQuote(value: string): string {
  return "'" + value.replace(/'/g, "''") + "'";
}

export function SshInstallDrawer(props: SshInstallDrawerProps) {
  if (!props.host) return null;
  return <SshInstallContent key={`${props.host.id}-${props.draft?.credentialId ?? 'manual'}`} {...props} host={props.host} />;
}

function SshInstallContent({ host, draft, onClose, onProvisioned }: SshInstallDrawerProps & { host: Host }) {
  const { message } = App.useApp();
  const [form] = Form.useForm();
  const [serverUrl, setServerUrl] = useState(window.location.origin);
  const [testing, setTesting] = useState(false);
  const [provisioning, setProvisioning] = useState(false);
  const [repairing, setRepairing] = useState(false);
  const [testResult, setTestResult] = useState<SSHTestResult>();
  const [fingerprint, setFingerprint] = useState('');
  const [installInfo, setInstallInfo] = useState<InstallCommand>();
  const [installLoading, setInstallLoading] = useState(false);
  const [installError, setInstallError] = useState<string>();
  const windowsHost = host.os === 'windows' || host.allowed_roots.some(isWindowsPath);
  const [activeTab, setActiveTab] = useState<'manual' | 'ssh'>(windowsHost ? 'manual' : 'ssh');
  const [manualOS, setManualOS] = useState<'linux' | 'windows'>(windowsHost ? 'windows' : 'linux');
  const [credentials, setCredentials] = useState<SSHCredential[]>([]);
  const [credentialsLoading, setCredentialsLoading] = useState(false);
  const [credentialsError, setCredentialsError] = useState<string>();
  const [fingerprintConfirmed, setFingerprintConfirmed] = useState(false);
  const [installChangesConfirmed, setInstallChangesConfirmed] = useState(false);
  const [repairChangesConfirmed, setRepairChangesConfirmed] = useState(false);
  const selectedCredentialValue = Form.useWatch('credential_id', form);
  const selectedCredentialId = typeof selectedCredentialValue === 'number' ? selectedCredentialValue : undefined;
  const installRoot = Form.useWatch('install_root', form) || '/usr/local';

  const resetVerification = () => {
    setTestResult(undefined);
    setFingerprint('');
    setFingerprintConfirmed(false);
    setInstallChangesConfirmed(false);
    setRepairChangesConfirmed(false);
  };

  const loadInstallCommand = useCallback(async () => {
    if (!installChangesConfirmed) return;
    setInstallLoading(true);
    setInstallError(undefined);
    try {
      const result = await api.installCommand(host.id, true);
      setInstallInfo(result);
      setServerUrl(result.server || window.location.origin);
    } catch (error) {
      setInstallError(error instanceof Error ? error.message : '注册令牌加载失败');
    } finally {
      setInstallLoading(false);
    }
  }, [host.id, installChangesConfirmed]);

  useEffect(() => {
    setServerUrl(window.location.origin);
    setTestResult(draft?.testResult);
    setFingerprint(draft?.testResult.fingerprint ?? '');
    setFingerprintConfirmed(false);
    setInstallChangesConfirmed(false);
    setRepairChangesConfirmed(false);
    setInstallInfo(undefined);
    setActiveTab(windowsHost ? 'manual' : 'ssh');
    setManualOS(windowsHost ? 'windows' : 'linux');
    form.resetFields();
  }, [host.id, windowsHost, draft, form]);

  useEffect(() => {
    if (activeTab === 'manual' && installChangesConfirmed && !installInfo) void loadInstallCommand();
  }, [activeTab, installChangesConfirmed, installInfo, loadInstallCommand]);

  useEffect(() => {
    const controller = new AbortController();
    setCredentialsLoading(true);
    setCredentialsError(undefined);
    api.sshCredentials(controller.signal)
      .then((items) => {
        setCredentials(items);
        if (draft) {
          const credential = items.find((item) => item.id === draft.credentialId);
          form.setFieldsValue({ credential_id: draft.credentialId, username: credential?.username ?? '', port: draft.port });
        }
      })
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) setCredentialsError(reason instanceof Error ? reason.message : 'SSH 凭据加载失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setCredentialsLoading(false);
      });
    return () => controller.abort();
  }, [draft, form]);

  const token = installInfo?.token ?? host.enrollment_token;
  const normalizedServer = serverUrl.replace(/\/$/, '');
  const allowedRootArgs = host.allowed_roots.map((root) => ` --allowed-root ${shellQuote(root)}`).join('');
  const installCommand = token
    ? `curl -fsSL ${shellQuote(`${normalizedServer}/install-agent.sh`)} | sudo bash -s -- --confirm-changes --server ${shellQuote(normalizedServer)} --token ${shellQuote(token)}${allowedRootArgs}`
    : '';
  const windowsRootArgs = host.allowed_roots.length ? ` -AllowedRoot @(${host.allowed_roots.map(psQuote).join(',')})` : '';
  const windowsCommand = token
    ? `powershell -NoProfile -ExecutionPolicy Bypass -Command "& ([scriptblock]::Create((Invoke-RestMethod -UseBasicParsing -Uri ${psQuote(`${normalizedServer}/install-agent.ps1`)}))) -ConfirmChanges -Server ${psQuote(normalizedServer)} -Token ${psQuote(token)}${windowsRootArgs}"`
    : '';

  const testConnection = async () => {
    let values: SSHFormValues;
    try {
      values = await form.validateFields(selectedCredentialId
        ? ['address', 'port']
        : ['address', 'port', 'username', 'password', 'private_key']);
    } catch {
      return;
    }
    if (!selectedCredentialId && !values.password && !values.private_key?.trim()) {
      message.warning('请选择已保存凭据，或输入密码 / 私钥。');
      return;
    }
    setTesting(true);
    resetVerification();
    try {
      const connection: SSHConnection = {
        credential_id: selectedCredentialId,
        address: values.address.trim(),
        port: Number(values.port),
        username: values.username?.trim() ?? '',
        password: selectedCredentialId ? '' : values.password ?? '',
        private_key: selectedCredentialId ? '' : values.private_key?.trim() ?? '',
        private_key_passphrase: selectedCredentialId ? '' : values.private_key_passphrase ?? '',
      };
      const result = await api.sshTest(host.id, connection);
      setTestResult(result);
      setFingerprint(result.fingerprint ?? '');
      message.success('SSH 连接成功，请核对主机指纹后安装。');
    } catch (error) {
      message.error(error instanceof Error ? error.message : 'SSH 测试失败');
    } finally {
      setTesting(false);
    }
  };

  const provision = async () => {
    let values: SSHFormValues;
    try {
      values = await form.validateFields();
    } catch {
      return;
    }
    if (!fingerprint) {
      message.warning('请先完成 SSH 测试并确认指纹。');
      return;
    }
    if (!selectedCredentialId && !values.password && !values.private_key?.trim()) {
      message.warning('请选择已保存凭据，或输入密码 / 私钥。');
      return;
    }
    if (!fingerprintConfirmed) {
      message.warning('请先核对并勾选确认主机指纹。');
      return;
    }
    if (!installChangesConfirmed) {
      message.warning('请先阅读并同意目标机配置变更。');
      return;
    }
    setProvisioning(true);
    try {
      const input: ProvisionInput = {
        credential_id: selectedCredentialId,
        address: values.address.trim(),
        port: Number(values.port),
        username: values.username?.trim() ?? '',
        password: selectedCredentialId ? '' : values.password ?? '',
        private_key: selectedCredentialId ? '' : values.private_key?.trim() ?? '',
        private_key_passphrase: selectedCredentialId ? '' : values.private_key_passphrase ?? '',
        fingerprint,
        sudo_password: selectedCredentialId ? '' : values.sudo_password ?? '',
        install_root: values.install_root.trim(),
        changes_confirmed: true,
      };
      await api.provision(host.id, input);
      message.success('安装指令已下发，主机上线后会自动同步状态。');
      setInstallChangesConfirmed(false);
      form.setFieldsValue({ password: '', private_key: '', sudo_password: '' });
      onProvisioned?.();
    } catch (error) {
      message.error(error instanceof Error ? error.message : '一键安装失败');
    } finally {
      setProvisioning(false);
    }
  };

  const repairPermissions = async () => {
    let values: SSHFormValues;
    try {
      values = await form.validateFields();
    } catch {
      return;
    }
    if (!fingerprint) {
      message.warning('请先完成 SSH 测试并确认指纹。');
      return;
    }
    if (!selectedCredentialId && !values.password && !values.private_key?.trim()) {
      message.warning('请选择已保存凭据，或输入密码 / 私钥。');
      return;
    }
    if (!fingerprintConfirmed) {
      message.warning('请先核对并勾选确认主机指纹。');
      return;
    }
    if (!repairChangesConfirmed) {
      message.warning('请先阅读并同意目录 ACL 变更。');
      return;
    }
    setRepairing(true);
    try {
      const input: PermissionRepairInput = {
        credential_id: selectedCredentialId,
        address: values.address.trim(),
        port: Number(values.port),
        username: values.username?.trim() ?? '',
        password: selectedCredentialId ? '' : values.password ?? '',
        private_key: selectedCredentialId ? '' : values.private_key?.trim() ?? '',
        private_key_passphrase: selectedCredentialId ? '' : values.private_key_passphrase ?? '',
        fingerprint,
        sudo_password: selectedCredentialId ? '' : values.sudo_password ?? '',
        changes_confirmed: true,
      };
      await api.repairPermissions(host.id, input);
      message.success('目录权限已修复，可返回文件页刷新。');
      setRepairChangesConfirmed(false);
      form.setFieldsValue({ password: '', private_key: '', sudo_password: '' });
      onProvisioned?.();
    } catch (error) {
      message.error(error instanceof Error ? error.message : '目录权限修复失败');
    } finally {
      setRepairing(false);
    }
  };

  const selectCredential = (value: number | 'manual') => {
    resetVerification();
    if (value === 'manual') return;
    const credential = credentials.find((item) => item.id === value);
    form.setFieldsValue({
      credential_id: value,
      port: credential?.port ?? 22,
      username: credential?.username ?? '',
      password: '',
      sudo_password: '',
      private_key: '',
      private_key_passphrase: '',
    });
  };

  const connectionTab = (
    <Form
      form={form}
      layout="vertical"
      initialValues={{
        credential_id: draft?.credentialId ?? 'manual',
        address: draft?.address ?? host.hostname ?? '',
        port: draft?.port ?? 22,
        username: 'root',
        password: '',
        private_key: '',
        private_key_passphrase: '',
        sudo_password: '',
        install_root: '/opt/orbit-console',
      }}
      className="ssh-form"
    >
      <Form.Item name="credential_id" label="认证方式" extra="选择已保存凭据时无需再次输入密码，也可切换为手动输入。">
        <Select
          loading={credentialsLoading}
          onChange={selectCredential}
          options={[
            { value: 'manual', label: '手动输入密码或私钥' },
            ...credentials.map((credential) => ({ value: credential.id, label: `${credential.name} · ${credential.username}@:${credential.port}` })),
          ]}
        />
      </Form.Item>
      {credentialsError && <Alert className="section-gap-small" type="warning" showIcon message="已保存凭据加载失败" description={credentialsError} />}
      {draft && <Alert className="section-gap-small" type="success" showIcon message="已使用一键添加时验证的 SSH 信息" description="请核对下方主机指纹并勾选确认，控制服务才会通过 SSH 安装 Agent。" />}
      <div className="form-grid two-columns">
        <Form.Item name="address" label="SSH 地址" rules={[{ required: true, message: '请输入 IP 或域名' }]}>
          <Input placeholder="192.168.1.10" onChange={resetVerification} />
        </Form.Item>
        <Form.Item name="port" label="端口" rules={[{ required: true }]}>
          <Input type="number" min={1} max={65535} onChange={resetVerification} />
        </Form.Item>
        <Form.Item name="username" label="用户名" rules={[{ required: true, message: '请输入 SSH 用户名' }]}>
          <Input placeholder="root" disabled={Boolean(selectedCredentialId)} onChange={resetVerification} />
        </Form.Item>
        <Form.Item name="sudo_password" label="sudo 密码" extra={selectedCredentialId ? '使用凭据中保存的 sudo 密码' : '免密 sudo 可留空'}>
          <Input.Password placeholder="可选" autoComplete="new-password" disabled={Boolean(selectedCredentialId)} />
        </Form.Item>
        <Form.Item name="password" label="SSH 密码" extra={selectedCredentialId ? '使用凭据中加密保存的密码' : '与私钥二选一'}>
          <Input.Password placeholder="与私钥二选一" autoComplete="new-password" disabled={Boolean(selectedCredentialId)} />
        </Form.Item>
        <Form.Item name="install_root" label="安装目录" rules={[{ required: true, message: '请输入安装目录' }]}>
          <Input placeholder="/opt/orbit-console" onChange={() => setInstallChangesConfirmed(false)} />
        </Form.Item>
      </div>
      <Form.Item name="private_key" label="SSH 私钥" extra="粘贴 PEM 格式私钥；使用私钥时无需填写密码。">
        <Input.TextArea rows={4} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" className="mono" disabled={Boolean(selectedCredentialId)} onChange={resetVerification} />
      </Form.Item>
      <Form.Item name="private_key_passphrase" label="私钥口令">
        <Input.Password placeholder="私钥已加密时填写" autoComplete="new-password" disabled={Boolean(selectedCredentialId)} />
      </Form.Item>
      {testResult && (
        <Alert
          className="section-gap"
          type="success"
          showIcon
          icon={<CheckCircleTwoTone />}
          message="SSH 连接已验证"
          description={
            <Descriptions size="small" column={1} items={[
              { key: 'fingerprint', label: '主机指纹', children: <Typography.Text copyable className="mono">{fingerprint}</Typography.Text> },
              ...Object.entries(testResult).filter(([key]) => key !== 'fingerprint').map(([key, value]) => ({
                key,
                label: key,
                children: typeof value === 'string' ? value : JSON.stringify(value),
              })),
            ]} />
          }
        />
      )}
      {testResult && (
        <Checkbox className="section-gap" checked={fingerprintConfirmed} onChange={(event) => setFingerprintConfirmed(event.target.checked)}>
          我已通过可信渠道核对上述主机指纹，确认安装到目标主机
        </Checkbox>
      )}
      <Alert
        className="section-gap"
        type="warning"
        showIcon
        message="安装 Agent 将修改目标机"
        description={
          <div>
            <div>创建 orbit-console 系统用户和用户组，以及 /var/lib/orbit-console-agent 目录。</div>
            <div>对允许目录递归添加 ACL：<Typography.Text code>u:orbit-console:rwX</Typography.Text>，并为目录添加默认 ACL。</div>
            <div>允许目录：<Typography.Text code>{host.allowed_roots.join('、')}</Typography.Text></div>
            <div>安装二进制到 <Typography.Text code>{installRoot}/bin/orbit-console-agent</Typography.Text>，写入并启用 <Typography.Text code>orbit-console-agent</Typography.Text> systemd 服务。</div>
            <div>不会跟随符号链接，不会修改 SSH 或防火墙配置。</div>
          </div>
        }
      />
      <Checkbox className="section-gap-small" checked={installChangesConfirmed} onChange={(event) => setInstallChangesConfirmed(event.target.checked)}>
        我已阅读并同意上述目标机配置变更
      </Checkbox>
      <Alert
        className="section-gap"
        type="warning"
        showIcon
        message="修复目录权限将修改目标机"
        description={`仅对允许目录递归添加或更新 orbit-console 的访问 ACL 和目录默认 ACL：${host.allowed_roots.join('、')}。不会重装 Agent，也不会修改 systemd 服务。`}
      />
      <Checkbox className="section-gap-small" checked={repairChangesConfirmed} onChange={(event) => setRepairChangesConfirmed(event.target.checked)}>
        我已阅读并同意上述目录 ACL 变更
      </Checkbox>
      <Space wrap>
        <Button icon={<SafetyCertificateOutlined />} onClick={testConnection} loading={testing}>{draft ? '重新测试连接' : '测试连接并获取指纹'}</Button>
        <Button type="primary" icon={<ThunderboltOutlined />} onClick={provision} loading={provisioning} disabled={!fingerprint || !fingerprintConfirmed || !installChangesConfirmed}>确认指纹并一键安装</Button>
        <Button icon={<SafetyCertificateOutlined />} onClick={repairPermissions} loading={repairing} disabled={!fingerprint || !fingerprintConfirmed || !repairChangesConfirmed}>修复目录权限</Button>
      </Space>
      <Alert
        className="section-gap"
        type="info"
        showIcon
        message="安全提示"
        description="请通过可信渠道核对指纹。安装命令将通过 SSH 在目标主机执行，凭据仅提交给控制服务。"
      />
    </Form>
  );

  const manualTab = (
    <Space direction="vertical" size="large" className="full-width">
      <Alert
        type="warning"
        showIcon
        message="手动安装也会修改目标机"
        description={manualOS === 'windows' ? (
          <div>
            <div>安装目录为 <Typography.Text code>%ProgramData%\orbit-console-agent</Typography.Text>，并注册计划任务 <Typography.Text code>OrbitConsoleAgent</Typography.Text>，以 SYSTEM 身份开机启动。</div>
            <div>Agent 以 SYSTEM 运行，无需修改目录 ACL。允许目录：<Typography.Text code>{host.allowed_roots.join('、')}</Typography.Text></div>
            <div>仅支持 Windows 10 及以上，需要在管理员 PowerShell 中执行。</div>
          </div>
        ) : (
          <div>
            <div>命令会创建 orbit-console 系统用户和目录，对允许目录递归添加 ACL，并安装、启用 systemd 服务。</div>
            <div>允许目录：<Typography.Text code>{host.allowed_roots.join('、')}</Typography.Text></div>
            <div>默认安装目录：<Typography.Text code>/usr/local/bin/orbit-console-agent</Typography.Text></div>
          </div>
        )}
      />
      <Checkbox
        checked={installChangesConfirmed}
        onChange={(event) => {
          setInstallChangesConfirmed(event.target.checked);
          if (!event.target.checked) {
            setInstallInfo(undefined);
            setInstallError(undefined);
          }
        }}
      >
        我已阅读并同意上述目标机配置变更
      </Checkbox>
      {!installChangesConfirmed ? (
        <Alert type="info" showIcon message="确认后才会生成注册令牌和安装命令" description="未确认时不会创建令牌，也不会显示可执行的安装命令。" />
      ) : installLoading ? (
        <Alert type="info" showIcon message="正在获取一次性注册令牌…" />
      ) : installError ? (
        <Alert type="error" showIcon message="注册令牌加载失败" description={installError} action={<Button onClick={() => void loadInstallCommand()}>重试</Button>} />
      ) : !token ? (
        <Alert type="warning" showIcon message="注册令牌不可用" description="请重试获取注册令牌，或使用 SSH 一键安装。" />
      ) : (
        <>
          <Alert type="warning" showIcon message="请妥善保存注册令牌" description="该令牌用于 Agent 注册，具有一次性使用限制，请勿在公开渠道传播。" />
          <div>
            <Typography.Text strong>Enrollment token</Typography.Text>
            <Input.TextArea className="mono section-gap-small" value={token} readOnly autoSize={{ minRows: 2, maxRows: 4 }} />
            <Button icon={<CopyOutlined />} onClick={() => void copyText(token).then(() => message.success('令牌已复制')).catch((reason: Error) => message.error(reason.message))}>复制令牌</Button>
          </div>
          <Form layout="vertical">
            <Form.Item label="控制服务地址" extra="请填写目标主机可以访问的地址，默认使用当前页面地址。">
              <Input
                value={serverUrl}
                onChange={(event) => {
                  setServerUrl(event.target.value);
                  setInstallChangesConfirmed(false);
                  setInstallInfo(undefined);
                }}
                placeholder="https://control.example.com"
              />
            </Form.Item>
          </Form>
          <Tabs
            size="small"
            activeKey={manualOS}
            onChange={(key) => setManualOS(key === 'windows' ? 'windows' : 'linux')}
            items={[
              {
                key: 'linux',
                label: 'Linux / sudo',
                children: (
                  <div>
                    <Input.TextArea className="mono command-box section-gap-small" value={installCommand} readOnly autoSize={{ minRows: 3, maxRows: 6 }} />
                    <Space>
                      <Button icon={<CopyOutlined />} onClick={() => void copyText(installCommand).then(() => message.success('安装命令已复制')).catch((reason: Error) => message.error(reason.message))}>复制命令</Button>
                      <Button loading={installLoading} onClick={() => void loadInstallCommand()}>刷新令牌</Button>
                    </Space>
                    <Typography.Paragraph type="secondary" className="form-tip">
                      默认从控制服务的 /install-agent.sh 获取安装脚本，并通过一次性 enrollment_token 注册。部署路径不同时，请按实际安装入口调整命令。
                    </Typography.Paragraph>
                  </div>
                ),
              },
              {
                key: 'windows',
                label: 'Windows 10+ / 管理员 PowerShell',
                children: (
                  <div>
                    <Input.TextArea className="mono command-box section-gap-small" value={windowsCommand} readOnly autoSize={{ minRows: 4, maxRows: 8 }} />
                    <Space>
                      <Button icon={<CopyOutlined />} onClick={() => void copyText(windowsCommand).then(() => message.success('安装命令已复制')).catch((reason: Error) => message.error(reason.message))}>复制命令</Button>
                    </Space>
                    <Typography.Paragraph type="secondary" className="form-tip">
                      在管理员 PowerShell 中执行。脚本从控制服务的 /install-agent.ps1 下载安装器，校验系统版本与允许目录后注册计划任务 OrbitConsoleAgent；日志写入 %ProgramData%\orbit-console-agent\agent.log。
                    </Typography.Paragraph>
                  </div>
                ),
              },
            ]}
          />
        </>
      )}
    </Space>
  );

  return (
    <Drawer
      title={`注册与安装 · ${host.name}`}
      open={Boolean(host)}
      onClose={onClose}
      width="min(760px, 95vw)"
    >
      <Tabs activeKey={activeTab} onChange={(key) => setActiveTab(key === 'manual' ? 'manual' : 'ssh')} items={[
        { key: 'manual', label: '令牌与手动安装', children: manualTab, forceRender: true },
        ...(windowsHost ? [] : [{ key: 'ssh', label: 'SSH 测试与安装', children: connectionTab, forceRender: true }]),
      ]} />
    </Drawer>
  );
}
