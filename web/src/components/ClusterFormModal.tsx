import { Alert, App, Button, Form, Input, Modal, Switch } from 'antd';
import { useState } from 'react';
import type { Cluster, ClusterInput, KuduClusterConfig } from '@/types';

interface ClusterFormModalProps {
  open: boolean;
  cluster?: Cluster;
  onClose: () => void;
  onSubmit: (input: ClusterInput) => Promise<void>;
}

interface ClusterFormValues {
  name: string;
  masters: string;
  kerberos_enabled?: boolean;
  kerberos_principal?: string;
  kerberos_keytab_path?: string;
  kerberos_krb5_conf_path?: string;
  enabled: boolean;
}

function validateAbsolutePath(_: unknown, value?: string): Promise<void> {
  const text = value?.trim();
  if (!text) return Promise.resolve();
  if (!text.startsWith('/') || /[\r\n\u0000]/.test(text)) {
    return Promise.reject(new Error('应为 Worker 主机上的绝对路径'));
  }
  return Promise.resolve();
}

function ClusterForm({ cluster, onClose, onSubmit }: Omit<ClusterFormModalProps, 'open'>) {
  const [form] = Form.useForm<ClusterFormValues>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();
  const kerberosEnabled = Form.useWatch('kerberos_enabled', form) ?? cluster?.config.kerberos_enabled ?? false;

  const submit = async (values: ClusterFormValues) => {
    setSaving(true);
    setError(undefined);
    try {
      if (cluster && cluster.type !== 'kudu') throw new Error('该表单只能编辑 Kudu 集群');
      const config: KuduClusterConfig = {
        ...cluster?.config,
        masters: values.masters.trim(),
        kerberos_enabled: Boolean(values.kerberos_enabled),
      };
      const principal = values.kerberos_principal?.trim() ?? '';
      const keytabPath = values.kerberos_keytab_path?.trim() ?? '';
      const krb5ConfPath = values.kerberos_krb5_conf_path?.trim() ?? '';
      if (principal) config.kerberos_principal = principal;
      else delete config.kerberos_principal;
      if (keytabPath) config.kerberos_keytab_path = keytabPath;
      else delete config.kerberos_keytab_path;
      if (krb5ConfPath) config.kerberos_krb5_conf_path = krb5ConfPath;
      else delete config.kerberos_krb5_conf_path;
      await onSubmit({
        name: values.name.trim(),
        type: 'kudu' as const,
        config,
        enabled: values.enabled,
      });
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '集群配置保存失败';
      setError(text);
      message.error(text);
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Form
        id="kudu-cluster-form"
        form={form}
        layout="vertical"
        initialValues={{
          name: cluster?.name ?? '',
          masters: cluster?.config.masters ?? '',
          kerberos_enabled: cluster?.config.kerberos_enabled ?? false,
          kerberos_principal: cluster?.config.kerberos_principal ?? '',
          kerberos_keytab_path: cluster?.config.kerberos_keytab_path ?? '',
          kerberos_krb5_conf_path: cluster?.config.kerberos_krb5_conf_path ?? '',
          enabled: cluster?.enabled ?? true,
        }}
        onFinish={submit}
        requiredMark="optional"
      >
        <Form.Item name="name" label="集群名称" rules={[{ required: true, whitespace: true, message: '请输入集群名称' }]}>
          <Input placeholder="例如：测试 Kudu 集群" maxLength={100} autoFocus />
        </Form.Item>
        <Form.Item
          name="masters"
          label="Master RPC 地址"
          rules={[
            { required: true, whitespace: true, message: '请输入 master 地址' },
            {
              pattern: /^[^\s,]+:\d+(?:\s*,\s*[^\s,]+:\d+)*$/,
              message: '格式应为 host:port，多个地址使用英文逗号分隔',
            },
          ]}
          extra="使用 Kudu master RPC 端口，不是 Master Web UI 端口。保存后可在列表中测试连接。"
        >
          <Input.TextArea
            className="code-editor"
            rows={3}
            placeholder="192.168.46.23:7051,192.168.46.23:7151,192.168.46.23:7251"
            spellCheck={false}
          />
        </Form.Item>
        <Form.Item
          name="kerberos_enabled"
          label="Kerberos 认证"
          valuePropName="checked"
          extra="大数据平台开启 Kerberos 时启用；Worker 通过 keytab 登录后访问 Kudu RPC。"
        >
          <Switch />
        </Form.Item>
        {kerberosEnabled && (
          <>
            <Form.Item
              name="kerberos_principal"
              label="Kerberos Principal"
              rules={[
                { required: true, whitespace: true, message: '请输入 Kerberos principal' },
                { pattern: /^\S+$/, message: 'principal 不能包含空白字符' },
              ]}
              extra="需要具备 Kudu 访问权限的客户端 principal，例如 orbit@EXAMPLE.COM。"
            >
              <Input placeholder="orbit@EXAMPLE.COM" maxLength={512} spellCheck={false} autoComplete="off" />
            </Form.Item>
            <Form.Item
              name="kerberos_keytab_path"
              label="Keytab 文件路径"
              rules={[
                { required: true, whitespace: true, message: '请输入 keytab 文件路径' },
                { validator: validateAbsolutePath },
              ]}
              extra="Worker 主机上的绝对路径，orbit-worker 账号必须可读；不能放在 /home 或 /root 下。"
            >
              <Input placeholder="/etc/security/keytabs/orbit.keytab" maxLength={1024} spellCheck={false} autoComplete="off" />
            </Form.Item>
            <Form.Item
              name="kerberos_krb5_conf_path"
              label="krb5.conf 路径"
              rules={[{ validator: validateAbsolutePath }]}
              extra="留空时使用 Worker 主机的默认 Kerberos 配置。"
            >
              <Input placeholder="/etc/krb5.conf" maxLength={1024} spellCheck={false} autoComplete="off" />
            </Form.Item>
          </>
        )}
        <Form.Item name="enabled" label="启用集群" valuePropName="checked" extra="停用后不会出现在 Kudu 工作台的集群选择器中。">
          <Switch />
        </Form.Item>
        <Alert
          className="section-gap-small"
          type="info"
          showIcon
          message="连接配置由控制平面保存，并通过 Java Worker 访问 Kudu；浏览器不会直接连接集群。"
        />
        <div className="modal-actions">
          <Button onClick={onClose} disabled={saving}>取消</Button>
          <Button type="primary" htmlType="submit" loading={saving}>{cluster ? '保存修改' : '添加集群'}</Button>
        </div>
      </Form>
    </>
  );
}

export function ClusterFormModal({ open, cluster, onClose, onSubmit }: ClusterFormModalProps) {
  return (
    <Modal
      title={cluster ? '编辑 Kudu 集群' : '添加 Kudu 集群'}
      open={open}
      onCancel={onClose}
      footer={null}
      width={560}
      destroyOnHidden
    >
      {open && <ClusterForm key={cluster?.id ?? 'new'} cluster={cluster} onClose={onClose} onSubmit={onSubmit} />}
    </Modal>
  );
}
