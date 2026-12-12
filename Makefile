PROTO_DIR := proto
OUT_DIR := .

# Usage: make protoc invite   (also accepts invite.proto or proto/invite.proto)
PROTO_NAME := $(basename $(notdir $(filter-out protoc,$(MAKECMDGOALS))))

.PHONY: protoc

protoc:
	$(if $(PROTO_NAME),,$(error missing file name, usage: make protoc <name>))
	@mkdir -p $(OUT_DIR)
	protoc --go_out=$(OUT_DIR) --go-grpc_out=$(OUT_DIR) $(foreach name,$(PROTO_NAME),$(PROTO_DIR)/$(name).proto)

# Make treats the file name as a second target; give it an empty rule so it doesn't fail.
ifneq ($(filter protoc,$(MAKECMDGOALS)),)
%:
	@:
endif
