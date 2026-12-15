import { Alert, Col, Form, Input, InputNumber, Row, Select, Space, Switch, Typography } from 'antd';
import type { FormInstance } from 'antd';
import { KUDU_TEST_COLUMN_TYPES } from '@/lib/kudu';

export function TestActionFields({ form }: { form: FormInstance }) {
  const actions = Form.useWatch('actions', form) ?? {};
  return (
    <Space direction="vertical" size="middle" className="full-width">
      <Alert
        type="info"
        showIcon
        message="固定执行顺序：删除随机行 → 添加测试列 → 添加生成行 → 自动创建表并填充测试数据"
        description="针对已选表按顺序执行删改动作；自动创建表会按规则创建新表并写入测试数据。操作会真实修改 Kudu，请在确认窗口核对目标表。"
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
      <div className="kudu-test-action-row kudu-test-action-row--column">
        <div className="kudu-test-action-copy">
          <Typography.Text strong>自动创建表并填充测试数据</Typography.Text>
          <Typography.Text type="secondary">每轮自动创建新表（自动生成表名、列结构和测试数据）；参数留空按自动设置，默认关闭。</Typography.Text>
        </div>
        <Form.Item name={['actions', 'createTables']} noStyle valuePropName="checked">
          <Switch aria-label="启用自动创建表" />
        </Form.Item>
        <Space wrap>
          <Form.Item name={['actions', 'createTableDatabase']} noStyle>
            <Input disabled={!actions.createTables} placeholder="库名（默认 default）" aria-label="自动建表库名" style={{ width: 170 }} maxLength={100} />
          </Form.Item>
          <Form.Item name={['actions', 'createTablePrefix']} noStyle>
            <Input disabled={!actions.createTables} placeholder="表前缀（默认 orbit_auto_）" aria-label="自动建表前缀" style={{ width: 220 }} maxLength={100} />
          </Form.Item>
          <Form.Item name={['actions', 'createTableCount']} noStyle>
            <InputNumber min={1} max={20} precision={0} disabled={!actions.createTables} placeholder="1" addonAfter="张 / 轮" aria-label="每轮创建表数" style={{ width: 140 }} />
          </Form.Item>
          <Form.Item name={['actions', 'createTableRows']} noStyle>
            <InputNumber min={1} max={100} precision={0} disabled={!actions.createTables} placeholder="5" addonAfter="行 / 表" aria-label="每表测试行数" style={{ width: 140 }} />
          </Form.Item>
        </Space>
      </div>
      <Row gutter={16}>
        <Col xs={24} md={12}><Typography.Text type="secondary" className="tiny-text">删除与新增可以同时启用；结构变更只支持加列。</Typography.Text></Col>
        <Col xs={24} md={12}><Typography.Text type="secondary" className="tiny-text">“替换上轮测试列”会先删除上一轮自动添加的列，再创建新列；自动建表参数留空时使用自动设置。</Typography.Text></Col>
      </Row>
    </Space>
  );
}
