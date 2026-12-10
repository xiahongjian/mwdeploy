package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mwdeploy/mwdeploy/internal/plugin"
)

func newPluginCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plugin",
		Short: "插件包工具",
		Long:  "校验插件包的清单、步骤、模板与参数 Schema。",
	}
	cmd.AddCommand(newValidateCmd())
	return cmd
}

func newValidateCmd() *cobra.Command {
	var strict bool
	cmd := &cobra.Command{
		Use:   "validate <plugin-dir>",
		Short: "校验插件包是否合法",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := args[0]
			res, err := plugin.ValidateDir(dir, Version)
			if err != nil {
				return fmt.Errorf("无法读取插件: %w", err)
			}

			m := res.Manifest
			status := "OK"
			if res.HasErrors() {
				status = "INVALID"
			} else if !res.Compatible {
				status = "INCOMPATIBLE"
			}
			fmt.Printf("插件: %s@%s (%s)\n", m.Metadata.Name, m.Metadata.Version, m.Metadata.DisplayName)
			fmt.Printf("路径: %s\n", res.Root)
			fmt.Printf("拓扑: ")
			names := make([]string, 0, len(m.Topologies))
			for _, t := range m.Topologies {
				names = append(names, fmt.Sprintf("%s(%d-%d)", t.Name, t.NodeRange.Min, t.NodeRange.Max))
			}
			fmt.Println(strings.Join(names, ", "))
			fmt.Printf("软件版本: ")
			versions := make([]string, 0, len(m.Software))
			for _, s := range m.Software {
				mark := ""
				if s.Default {
					mark = "*"
				}
				versions = append(versions, s.Version+mark)
			}
			fmt.Println(strings.Join(versions, ", "))
			fmt.Println(strings.Repeat("-", 60))

			errCount, warnCount := 0, 0
			for _, issue := range res.Issues {
				if issue.Severity == plugin.SeverityError {
					errCount++
				} else {
					warnCount++
				}
				fmt.Println("  " + issue.String())
			}
			if errCount == 0 && warnCount == 0 {
				fmt.Println("  未发现问题")
			}
			fmt.Println(strings.Repeat("-", 60))
			fmt.Printf("结果: %s（错误 %d，警告 %d）\n", status, errCount, warnCount)

			if res.HasErrors() || (strict && warnCount > 0) {
				return fmt.Errorf("插件校验未通过")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&strict, "strict", false, "把警告也视为失败")
	return cmd
}
