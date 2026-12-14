resource "maas_node_script" "tf_node_script" {
  script = base64encode(file("${path.module}/scripts/dummy.sh"))
}

resource "maas_node_script" "tf_node_script_inline" {
  script = base64encode(<<-EOF
#!/bin/bash
# --- Start MAAS 1.0 script metadata ---
# name: tf-node-script
# script_type: commissioning
# --- End MAAS 1.0 script metadata ---

echo "Hello MAAS!"
EOF
  )
}
