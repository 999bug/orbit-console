import { Alert, Col, Form, InputNumber, Row, Select, Space, Switch, Typography } from 'antd';
import type { FormInstance } from 'antd';
import { KUDU_TEST_COLUMN_TYPES } from '@/lib/kudu';

export function TestActionFields({ form }: { form: FormInstance }) {
  const actions = Form.useWatch('actions', form) ?? {};
  return (
    <Space direction="vertical" size="middle" className="full-width">
      <Alert
        type="info"
        showIcon
        message="固定执行顺序：删除随机行 → 添加测试列 → 添加生成行"
        description="每张表都会按这个顺序执行。操作会真实修改 Kudu，请在确认窗口核对目标表。"
      />
      <div className="kudu-test-action-row">
        <div className="kudu-test-action-copy">
          <Typography.Text strong>删除随机行</Typography.Text>
          <Typography.Text type="secondary">扫描主键后随机选择，不删除整张表。</Typography.Text>
        </div>
        <Form.Item name={['actions', 'deleteRows']} noStyle valuePropName="checked">
          <Switch aria-label="启用删除随机行" />
        </Form.Item>
        <Form.Item name={['actions', 'deleteCount']} noStyle>
          <InputNumber min={1} max={100} precision={0} disabled={!actions.deleteRows} addonAfter="行 / 表" aria-label="每表删除行数" style={{ width: 150 }} />
        </Form.Item>
      </div>
      <div className="kudu-test-action-row kudu-test-action-row--column">
        <div className="kudu-test-action-copy">
          <Typography.Text strong>添加测试列</Typography.Text>
          <Typography.Text type="secondary">添加可空列，用于验证结构变更与备份恢复。</Typography.Text>
        </div>
        <Form.Item name={['actions', 'addColumn']} noStyle valuePropName="checked">
          <Switch aria-label="启用添加测试列" />
        </Form.Item>
        <Space wrap>
          <Form.Item name={['actions', 'columnType']} noStyle>
            <Select disabled={!actions.addColumn} aria-label="测试列类型" options={KUDU_TEST_COLUMN_TYPES.map((value) => ({ value }))} style={{ width: 150 }} />
          </Form.Item>
          <Form.Item name={['actions', 'columnMode']} noStyle>
            <Select disabled={!actions.addColumn} aria-label="测试列模式" style={{ width: 180 }} options={[{ value: 'REPLACE', label: '替换上轮测试列' }, { value: 'ONCE', label: '保留并继续添加' }]} />
          </Form.Item>
        </Space>
      </div>
      <div className="kudu-test-action-row">
        <div className="kudu-test-action-copy">
          <Typography.Text strong>添加生成行</Typography.Text>
          <Typography.Text type="secondary">按表结构生成合法值，并避让已有主键。</Typography.Text>
        </div>
        <Form.Item name={['actions', 'addRows']} noStyle valuePropName="checked">
          <Switch aria-label="启用添加生成行" />
        </Form.Item>
        <Form.Item name={['actions', 'addCount']} noStyle>
          <InputNumber min={1} max={100} precision={0} disabled={!actions.addRows} addonAfter="行 / 表" aria-label="每表新增行数" style={{ width: 150 }} />
        </Form.Item>
      </div>
      <Row gutter={16}>
        <Col xs={24} md={12}><Typography.Text type="secondary" className="tiny-text">删除与新增可以同时启用；结构变更只支持加列。</Typography.Text></Col>
        <Col xs={24} md={12}><Typography.Text type="secondary" className="tiny-text">“替换上轮测试列”会先删除上一轮自动添加的列，再创建新列。</Typography.Text></Col>
      </Row>
    </Space>
  );
}
