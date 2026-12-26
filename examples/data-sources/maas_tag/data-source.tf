data "maas_tag" "web" {
  name = "web"
}

output "web_machines" {
  value = data.maas_tag.web.machines
}
