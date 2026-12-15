package adaptor

// Ark (Volcengine 方舟) exposes the OpenAI chat and image protocols under an
// /api/v3 base URL. Its wire format is identical to OpenAI, so the Ark
// adaptors embed the OpenAI implementations rather than duplicating them; this
// file exists so any Ark-specific behavior (for example endpoint defaults or
// model id handling) has one obvious home.
type arkTextAdaptor struct {
	openAITextAdaptor
}

type arkImageAdaptor struct {
	openAIImageAdaptor
}
