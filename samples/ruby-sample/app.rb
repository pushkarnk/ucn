require "json"
require "sinatra/base"

class SampleApp < Sinatra::Base
  set :greeting_id, 0

  before do
    content_type :json
  end

  helpers do
    def format_greeting(name)
      name = name.to_s.strip
      name = "World" if name.empty?
      "Hello, #{name.capitalize}!"
    end
  end

  get "/" do
    JSON.generate(status: "Namaste, Ubuntu!", service: "ruby-sample")
  end

  get "/health" do
    JSON.generate(status: "healthy")
  end

  get "/api/greeting" do
    settings.greeting_id += 1
    JSON.generate(id: settings.greeting_id, content: format_greeting(params["name"]))
  end
end
