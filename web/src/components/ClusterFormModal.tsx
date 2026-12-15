import { Alert, App, Button, Checkbox, Form, Input, InputNumber, Modal, Select, Switch } from 'antd';
import { useState } from 'react';
import { CLUSTER_TYPE_LABELS, CLUSTER_TYPES, PLATFORM_OPTIONS } from '@/lib/datasource';
import type { Cluster, ClusterConfig, ClusterInput, ClusterPlatform, ClusterType } from '@/types';

interface ClusterFormModalProps {
  open: boolean;
  cluster?: Cluster;
  onClose: () => void;
  onSubmit: (input: ClusterInput) => Promise<void>;
}

interface ClusterFormValues {
  type: ClusterType;
  name: string;
  enabled: boolean;
  platform?: ClusterPlatform;
  masters?: string;
  default_fs?: string;
  config_path?: string;
  config_dir?: string;
  ha?: boolean;
  username?: string;
  allowed_paths?: string;
  address?: string;
  port?: number;
  zk_quorum?: string;
  zk_port?: number;
  zk_namespace?: string;
  hive_server_principal?: string;
  sasl_qop?: string;
  password?: string;
  clear_password?: boolean;
  allowed_database_prefixes?: string;
  zookeeper_quorum?: string;
  zookeeper_port?: number;
  znode_parent?: string;
  zookeeper_server_principal?: string;
  allowed_namespaces?: string;
  kerberos_enabled?: boolean;
  kerberos_principal?: string;
  kerberos_keytab_path?: string;
  kerberos_krb5_conf_path?: string;
}

function validateAbsolutePath(_: unknown, value?: string): Promise<void> {
  const text = value?.trim();
  if (!text) return Promise.resolve();
  if (!text.startsWith('/') || /[\r\n\u0000]/.test(text)) {
    return Promise.reject(new Error('应为 Worker 主机上的绝对路径'));
  }
  return Promise.resolve();
}

function splitLines(value?: string): string[] {
  return (value ?? '').split(/[\n,，]/).map((item) => item.trim()).filter(Boolean);
}

function emptyToUndefined(value?: string): string | undefined {
  const trimmed = value?.trim();
  return trimmed ? trimmed : undefined;
}

function buildConfig(values: ClusterFormValues, existing?: Cluster): ClusterConfig {
  const config: ClusterConfig = {};
  if (values.kerberos_enabled) {
    config.kerberos_enabled = true;
    if (emptyToUndefined(values.kerberos_principal)) config.kerberos_principal = values.kerberos_principal!.trim();
    if (emptyToUndefined(values.kerberos_keytab_path)) config.kerberos_keytab_path = values.kerberos_keytab_path!.trim();
    if (emptyToUndefined(values.kerberos_krb5_conf_path)) config.kerberos_krb5_conf_path = values.kerberos_krb5_conf_path!.trim();
  } else {
    config.kerberos_enabled = false;
  }
  switch (values.type) {
    case 'kudu':
      config.masters = values.masters?.trim() ?? '';
      break;
    case 'hdfs':
      config.platform = values.platform;
      if (emptyToUndefined(values.default_fs)) config.default_fs = values.default_fs!.trim();
      if (emptyToUndefined(values.config_path)) config.config_path = values.config_path!.trim();
      config.ha = Boolean(values.ha);
      if (emptyToUndefined(values.username)) config.username = values.username!.trim();
      if (splitLines(values.allowed_paths).length) config.allowed_paths = splitLines(values.allowed_paths);
      break;
    case 'hive':
      config.platform = values.platform;
      if (emptyToUndefined(values.config_path)) config.config_path = values.config_path!.trim();
      config.ha = Boolean(values.ha);
      if (values.ha) {
        if (emptyToUndefined(values.zk_quorum)) config.zk_quorum = values.zk_quorum!.trim();
        if (values.zk_port) config.zk_port = Number(values.zk_port);
        if (emptyToUndefined(values.zk_namespace)) config.zk_namespace = values.zk_namespace!.trim();
      } else {
        if (emptyToUndefined(values.address)) config.address = values.address!.trim();
        if (values.port) config.port = Number(values.port);
      }
      if (emptyToUndefined(values.hive_server_principal)) config.hive_server_principal = values.hive_server_principal!.trim();
      if (emptyToUndefined(values.sasl_qop)) config.sasl_qop = values.sasl_qop!.trim();
      if (emptyToUndefined(values.username)) config.username = values.username!.trim();
      if (values.password) config.password = values.password;
      if (values.clear_password) config.clear_password = true;
      if (splitLines(values.allowed_database_prefixes).length) {
        config.allowed_database_prefixes = splitLines(values.allowed_database_prefixes);
      }
      if (emptyToUndefined(values.zookeeper_server_principal)) {
        config.zookeeper_server_principal = values.zookeeper_server_principal!.trim();
      }
      break;
    case 'hbase':
      config.platform = values.platform;
      if (emptyToUndefined(values.config_dir)) config.config_dir = values.config_dir!.trim();
      if (emptyToUndefined(values.zookeeper_quorum)) config.zookeeper_quorum = values.zookeeper_quorum!.trim();
      if (values.zookeeper_port) config.zookeeper_port = Number(values.zookeeper_port);
      if (emptyToUndefined(values.znode_parent)) config.znode_parent = values.znode_parent!.trim();
      if (emptyToUndefined(values.zookeeper_server_principal)) {
        config.zookeeper_server_principal = values.zookeeper_server_principal!.trim();
      }
      if (splitLines(values.allowed_namespaces).length) config.allowed_namespaces = splitLines(values.allowed_namespaces);
      break;
  }
  void existing;
  return config;
}

function ClusterForm({ cluster, onClose, onSubmit }: Omit<ClusterFormModalProps, 'open'>) {
  const [form] = Form.useForm<ClusterFormValues>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();
  const type = Form.useWatch('type', form) ?? cluster?.type ?? 'kudu';
  const platform = Form.useWatch('platform', form) ?? cluster?.config?.platform ?? 'apache';
  const kerberosEnabled = Form.useWatch('kerberos_enabled', form) ?? cluster?.config?.kerberos_enabled ?? false;
  const ha = Form.useWatch('ha', form) ?? cluster?.config?.ha ?? false;
  const config = cluster?.config ?? {};

  const submit = async (values: ClusterFormValues) => {
    setSaving(true);
    setError(undefined);
    try {
      const payload: ClusterInput = {
        name: values.name.trim(),
        type: cluster?.type ?? values.type,
        config: buildConfig({ ...values, type: cluster?.type ?? values.type }, cluster),
        enabled: values.enabled,
      };
      await onSubmit(payload);
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '集群配置保存失败';
      setError(text);
      message.error(text);
    } finally {
      setSaving(false);
    }
  };

  const initialValues: ClusterFormValues = {
    type: cluster?.type ?? 'kudu',
    name: cluster?.name ?? '',
    enabled: cluster?.enabled ?? true,
    platform: (config.platform as ClusterPlatform | undefined) ?? 'apache',
    masters: config.masters ?? '',
    default_fs: config.default_fs ?? '',
    config_path: config.config_path ?? '',
    config_dir: config.config_dir ?? '',
    ha: Boolean(config.ha),
    username: config.username ?? '',
    allowed_paths: (config.allowed_paths ?? []).join('\n'),
    address: config.address ?? '',
    port: config.port ? Number(config.port) : 10000,
    zk_quorum: config.zk_quorum ?? '',
    zk_port: config.zk_port ? Number(config.zk_port) : undefined,
    zk_namespace: config.zk_namespace ?? 'hiveserver2',
    hive_server_principal: config.hive_server_principal ?? '',
    sasl_qop: config.sasl_qop ?? '',
    password: '',
    clear_password: false,
    allowed_database_prefixes: (config.allowed_database_prefixes ?? []).join('\n'),
    zookeeper_quorum: config.zookeeper_quorum ?? '',
    zookeeper_port: config.zookeeper_port ? Number(config.zookeeper_port) : undefined,
    znode_parent: config.znode_parent ?? '/hbase',
    zookeeper_server_principal: config.zookeeper_server_principal ?? '',
    allowed_namespaces: (config.allowed_namespaces ?? []).join('\n'),
    kerberos_enabled: Boolean(config.kerberos_enabled),
    kerberos_principal: config.kerberos_principal ?? '',
    kerberos_keytab_path: config.kerberos_keytab_path ?? '',
    kerberos_krb5_conf_path: config.kerberos_krb5_conf_path ?? '',
  };
  const typeLabel = CLUSTER_TYPE_LABELS[type];
  const passwordConfigured = Boolean(config.password_configured);

  return (
    <>
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Form
        id="cluster-form"
        form={form}
        layout="vertical"
        initialValues={initialValues}
        onFinish={submit}
        requiredMark="optional"
      >
        <div className="form-grid two-columns">
          <Form.Item name="type" label="集群类型" rules={[{ required: true, message: '请选择集群类型' }]}>
            <Select
              disabled={Boolean(cluster)}
              options={CLUSTER_TYPES.map((item) => ({ value: item, label: CLUSTER_TYPE_LABELS[item] }))}
            />
          </Form.Item>
          <Form.Item name="name" label="集群名称" rules={[{ required: true, whitespace: true, message: '请输入集群名称' }]}>
            <Input placeholder={`例如：测试 ${typeLabel} 集群`} maxLength={100} autoFocus />
          </Form.Item>
        </div>

        {type !== 'kudu' && (
          <Form.Item
            name="platform"
            label="所属平台"
            rules={[{ required: true, message: '请选择平台' }]}
            extra="Worker 平台必须与集群平台一致；不同平台使用对应的客户端依赖构建的 Worker JAR。"
          >
            <Select options={PLATFORM_OPTIONS} />
          </Form.Item>
        )}

        {type === 'kudu' && (
          <Form.Item
            name="masters"
            label="Master RPC 地址"
            rules={[
              { required: true, whitespace: true, message: '请输入 master 地址' },
              { pattern: /^[^\s,]+:\d+(?:\s*,\s*[^\s,]+:\d+)*$/, message: '格式应为 host:port，多个地址使用英文逗号分隔' },
            ]}
            extra="使用 Kudu master RPC 端口，不是 Master Web UI 端口。"
          >
            <Input.TextArea className="code-editor" rows={2} placeholder="10.0.0.10:7051,10.0.0.11:7051" spellCheck={false} />
          </Form.Item>
        )}

        {type === 'hdfs' && (
          <>
            <Form.Item name="default_fs" label="defaultFS" extra="如 hdfs://nameservice 或 hdfs://namenode:8020；与配置文件路径至少填一项。">
              <Input placeholder="hdfs://nameservice" spellCheck={false} />
            </Form.Item>
            <Form.Item name="config_path" label="Hadoop 配置路径" rules={[{ validator: validateAbsolutePath }]}
              extra="Worker 主机上的 core-site.xml / hdfs-site.xml 所在目录或文件路径，用于自动读取 HA 等配置。">
              <Input placeholder="/etc/hadoop/conf" spellCheck={false} />
            </Form.Item>
            <div className="form-grid two-columns">
              <Form.Item name="username" label="访问用户名（简单认证）" extra="未开启 Kerberos 时使用，默认 hdfs。">
                <Input placeholder="hdfs" />
              </Form.Item>
              <Form.Item name="ha" label="HDFS HA" valuePropName="checked">
                <Switch />
              </Form.Item>
            </div>
            <Form.Item name="allowed_paths" label="允许操作的 HDFS 路径（每行一个）"
              extra="留空不限制；填写后 Worker 拒绝范围外路径。建议填写测试根路径，例如 /backup-test。">
              <Input.TextArea rows={2} placeholder="/backup-test" spellCheck={false} />
            </Form.Item>
          </>
        )}

        {type === 'hive' && (
          <>
            <Form.Item name="config_path" label="Hive 配置路径" rules={[{ validator: validateAbsolutePath }]}
              extra="Worker 主机上的 hive-site.xml 目录/文件路径，可同时读取 hiveclient.properties、core-site.xml。">
              <Input placeholder="/etc/hive/conf" spellCheck={false} />
            </Form.Item>
            <Form.Item name="ha" label="HiveServer2 HA（ZooKeeper 服务发现）" valuePropName="checked">
              <Switch />
            </Form.Item>
            {ha ? (
              <div className="form-grid three-columns">
                <Form.Item name="zk_quorum" label="ZooKeeper Quorum" rules={[{ required: true, whitespace: true, message: '请输入 ZooKeeper 地址' }]}>
                  <Input placeholder="zk1,zk2" spellCheck={false} />
                </Form.Item>
                <Form.Item name="zk_port" label="ZK 端口" extra={platform === 'fi6.5.1' ? 'FusionInsight 默认 24002' : '默认 2181'}>
                  <InputNumber min={1} max={65535} style={{ width: '100%' }} />
                </Form.Item>
                <Form.Item name="zk_namespace" label="ZK Namespace">
                  <Input placeholder="hiveserver2" />
                </Form.Item>
              </div>
            ) : (
              <div className="form-grid two-columns">
                <Form.Item name="address" label="HiveServer2 地址" rules={[{ required: true, whitespace: true, message: '请输入 HiveServer2 地址' }]}>
                  <Input placeholder="10.0.0.10" spellCheck={false} />
                </Form.Item>
                <Form.Item name="port" label="端口" rules={[{ required: true, message: '请输入端口' }]}>
                  <InputNumber min={1} max={65535} style={{ width: '100%' }} />
                </Form.Item>
              </div>
            )}
            <div className="form-grid two-columns">
              <Form.Item name="hive_server_principal" label="Hive Server Principal"
                extra="Kerberos 时覆盖 hive-site.xml 中的 hive.server2.authentication.kerberos.principal。">
                <Input placeholder="hive/_HOST@EXAMPLE.COM" spellCheck={false} />
              </Form.Item>
              <Form.Item name="sasl_qop" label="SASL QoP">
                <Select allowClear options={[
                  { value: 'auth', label: 'auth' },
                  { value: 'auth-int', label: 'auth-int' },
                  { value: 'auth-conf', label: 'auth-conf' },
                ]} />
              </Form.Item>
            </div>
            <div className="form-grid two-columns">
              <Form.Item name="username" label="用户名">
                <Input placeholder="hive" autoComplete="off" />
              </Form.Item>
              <Form.Item name="password" label="密码" extra={passwordConfigured ? '已保存加密密码，留空保持不变。' : '非 Kerberos 集群按服务端认证方式填写。'}>
                <Input.Password placeholder={passwordConfigured ? '已配置，留空保持不变' : '可选'} autoComplete="new-password" />
              </Form.Item>
            </div>
            {passwordConfigured && (
              <Form.Item name="clear_password" valuePropName="checked">
                <Checkbox>清除已保存的 Hive 密码</Checkbox>
              </Form.Item>
            )}
            <div className="form-grid two-columns">
              <Form.Item name="zookeeper_server_principal" label="ZooKeeper Server Principal"
                extra="默认仅 FusionInsight 注入 zookeeper/hadoop.hadoop.com@HADOOP.COM。">
                <Input placeholder="zookeeper/hadoop.hadoop.com@HADOOP.COM" spellCheck={false} />
              </Form.Item>
              <Form.Item name="allowed_database_prefixes" label="允许的 Hive 库前缀（每行一个）"
                extra="例如 orbit_test；留空不限制。">
                <Input.TextArea rows={2} placeholder="orbit_test" spellCheck={false} />
              </Form.Item>
            </div>
          </>
        )}

        {type === 'hbase' && (
          <>
            <Form.Item name="config_dir" label="HBase 配置目录" rules={[{ validator: validateAbsolutePath }]}
              extra="Worker 主机上的 hbase-site.xml / core-site.xml 所在目录；与 ZooKeeper 地址至少填一项。">
              <Input placeholder="/etc/hbase/conf" spellCheck={false} />
            </Form.Item>
            <div className="form-grid three-columns">
              <Form.Item name="zookeeper_quorum" label="ZooKeeper Quorum">
                <Input placeholder="zk1,zk2" spellCheck={false} />
              </Form.Item>
              <Form.Item name="zookeeper_port" label="ZK 端口">
                <InputNumber min={1} max={65535} placeholder="2181" style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item name="znode_parent" label="ZNode Parent">
                <Input placeholder="/hbase" spellCheck={false} />
              </Form.Item>
            </div>
            <div className="form-grid two-columns">
              <Form.Item name="zookeeper_server_principal" label="ZooKeeper Server Principal">
                <Input placeholder="zookeeper/hadoop.hadoop.com@HADOOP.COM" spellCheck={false} />
              </Form.Item>
              <Form.Item name="allowed_namespaces" label="允许的 Namespace（每行一个）"
                extra="留空不限制；default 表示默认命名空间。">
                <Input.TextArea rows={2} placeholder="orbit_test" spellCheck={false} />
              </Form.Item>
            </div>
          </>
        )}

        <Form.Item
          name="kerberos_enabled"
          label="Kerberos 认证"
          valuePropName="checked"
          extra="大数据平台开启 Kerberos 时启用；Worker 通过 keytab 登录。"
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
            <Form.Item name="kerberos_krb5_conf_path" label="krb5.conf 路径" rules={[{ validator: validateAbsolutePath }]}
              extra="留空时使用 Worker 主机的默认 Kerberos 配置。">
              <Input placeholder="/etc/krb5.conf" maxLength={1024} spellCheck={false} autoComplete="off" />
            </Form.Item>
          </>
        )}
        <Form.Item name="enabled" label="启用集群" valuePropName="checked" extra="停用后不会出现在工作台的集群选择器中。">
          <Switch />
        </Form.Item>
        <Alert
          className="section-gap-small"
          type="info"
          showIcon
          message="连接配置由控制平面保存，并通过平台匹配的 Java Worker 访问集群；浏览器不会直接连接集群。"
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
      title={cluster ? `编辑${CLUSTER_TYPE_LABELS[cluster.type]}集群` : '添加数据源集群'}
      open={open}
      onCancel={onClose}
      footer={null}
      width={720}
      destroyOnHidden
    >
      {open && <ClusterForm key={cluster?.id ?? 'new'} cluster={cluster} onClose={onClose} onSubmit={onSubmit} />}
    </Modal>
  );
}
